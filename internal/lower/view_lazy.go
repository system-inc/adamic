package lower

import (
	"errors"
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
	"strconv"
	"strings"
)

// Unsupported contracts are descriptors, never certificates. Their users must
// refuse at a demanded read. Cast admission does not inspect their payloads.
func (lowering *lowering) viewContract(node *ast.Node, target *checker.Type) (ir.ViewContractID, error) {
	// Every ViewContractTypes key is the id of a type asked here, so a view's walk can name each
	// contract's types (viewSchema, #5d9y3rs).
	if lowering.viewContractTargets == nil {
		lowering.viewContractTargets = map[int]*checker.Type{}
	}
	lowering.viewContractTargets[int(target.Id())] = target
	if lowering.result.ViewContractTypes == nil {
		lowering.result.ViewContractTypes = map[int]ir.ViewContractID{}
	}
	if id := lowering.result.ViewContractTypes[int(target.Id())]; id != 0 {
		return id, nil
	}
	family := lowering.unsupportedViewFamily(target)
	if of, known := lowering.viewRepresentation(
		target,
	); target.Flags()&checker.TypeFlagsUnion != 0 && (!interfaceScalar(target) || !known || of == ir.Union) {
		return viewUnionContractHook(
			lowering,
			node,
			target,
			func(child *checker.Type) (ir.ViewContractID, error) { return lowering.viewContract(node, child) },
		)
	}
	if lowering.isArrayType(target) || checker.IsTupleType(target) {
		return lowering.unionAggregateContract(node, target)
	}
	if lowering.callableViewContract(target) {
		family = "callable"
	}
	if family == "" {
		if target.Flags()&checker.TypeFlagsIntersection != 0 {
			lowering.intersectionViewDepth++
		}
		id, strictViewContractError := lowering.strictViewContract(node, target)
		if target.Flags()&checker.TypeFlagsIntersection != 0 {
			lowering.intersectionViewDepth--
		}
		if strictViewContractError == nil {
			return id, nil
		}
		family = "representation conversion"
	}
	return lowering.unsupportedViewContract(target, family), nil
}

// unsupportedViewContract writes target's descriptor for family and gives its id. A failing family
// adapter may have reserved target's recursive id already, with a contract it never finished, so the
// descriptor takes that id and no later lookup of target finds the half-built one.
func (lowering *lowering) unsupportedViewContract(target *checker.Type, family string) ir.ViewContractID {
	id := lowering.result.ViewContractTypes[int(target.Id())]
	descriptor := ir.ViewContract{
		Kind:        ir.ViewUnknown,
		Name:        lowering.checker.TypeToString(target),
		Unsupported: family,
	}
	if id == 0 {
		id = ir.ViewContractID(len(lowering.result.ViewContracts) + 1)
		lowering.result.ViewContracts = append(lowering.result.ViewContracts, descriptor)
		lowering.result.ViewContractTypes[int(target.Id())] = id
	} else {
		lowering.result.ViewContracts[id-1] = descriptor
	}
	return id
}

// unbuiltFieldFamily begins the family of a field whose own contract couldn't be built, the rest
// being why (unbuiltFieldContract). It's the field's alone: its object keeps a contract, and its
// siblings their checks.
const unbuiltFieldFamily = "field contract not built: "

// unbuiltFieldContract is the field contract of a property whose type's contract build stopped with
// err, inside an object's or a union's field loop: an unsupported descriptor naming err's reason,
// never its place, so a demanded read of the field is NotYet in words of its own and the object
// keeps its contract. Only a NotYet is the field's to hold; any other error is the object's, given
// back.
func (lowering *lowering) unbuiltFieldContract(field *checker.Type, buildError error) (ir.ViewContractID, error) {
	var notYet *NotYet
	if !errors.As(buildError, &notYet) {
		return 0, buildError
	}
	return lowering.unsupportedViewContract(field, unbuiltFieldFamily+notYet.What), nil
}

func (lowering *lowering) unsupportedViewFamily(target *checker.Type) string {
	if lowering.phantomUndefined(target) || target.Flags()&checker.TypeFlagsUndefined != 0 {
		return ""
	}
	if base := lowering.phantomBase(target); base != nil && interfaceScalar(base) {
		return ""
	}
	flags := target.Flags()
	switch {
	case flags&checker.TypeFlagsAny != 0:
		return "any"
	case flags&checker.TypeFlagsUnknown != 0:
		return "unknown"
	case flags&checker.TypeFlagsNever != 0:
		return "never"
	case flags&checker.TypeFlagsTypeParameter != 0:
		return "generic"
	case flags&checker.TypeFlagsIntersection != 0:
		return lowering.intersectionViewFamily(target)
	case flags&checker.TypeFlagsNull != 0:
		return ""
	case flags&checker.TypeFlagsUndefined != 0:
		return "nullish"
	case isClassInstance(target):
		return "nominal class"
	case lowering.isLibraryType(target, "Map", "ReadonlyMap", "Set", "ReadonlySet"):
		return "collection"
	case checker.IsTupleType(target):
		return "tuple"
	case flags&checker.TypeFlagsObject != 0 &&
		len(lowering.checker.GetIndexInfosOfType(target)) != 0 &&
		!lowering.isArrayType(target):
		return "dictionary"
	}

	return ""
}

// intersectionViewDepthBound is how many intersections deep a view's contract is built, each inside
// a field of the one before. Past it the contract is a descriptor, and a demanded read is NotYet.
const intersectionViewDepthBound = 8

// intersectionPastDepthBound is the family of an intersection nested past intersectionViewDepthBound.
var intersectionPastDepthBound = "intersection nested past the depth bound of " +
	strconv.Itoa(intersectionViewDepthBound)

// An intersection of plain object types is described by its resolved properties, each with its
// refined type: the checker gives true for boolean & true and Identifier for DeclarationName &
// Identifier, so a read checks the narrower type and never the base's. Any other member keeps the
// intersection unsupported: a type parameter has no layout to describe, a callable member would
// lose its signature, and a member with a family of its own (a class instance's nominal check, an
// index signature's dictionary, a collection, a tuple) would lose that.
func (lowering *lowering) intersectionViewFamily(target *checker.Type) string {
	if !lowering.plainObjectIntersection(target) {
		return "intersection"
	}
	if lowering.intersectionViewDepth >= intersectionViewDepthBound {
		return intersectionPastDepthBound
	}
	return ""
}

// plainObjectIntersection is whether every member of an intersection is a plain object type, and
// it isn't the present half of a Weak<Target>, which is kept weakly.
func (lowering *lowering) plainObjectIntersection(target *checker.Type) bool {
	if target.Flags()&checker.TypeFlagsIntersection == 0 || lowering.weakTarget(target) != nil {
		return false
	}
	for _, member := range target.Types() {
		if member.Flags()&checker.TypeFlagsObject == 0 ||
			lowering.isArrayType(member) ||
			lowering.callableViewContract(member) ||
			lowering.unsupportedViewFamily(member) != "" {
			return false
		}
	}
	return true
}

// Demand uses the same allocations, joined arguments/results and projected
// stores as shape certification. Unknown is never an empty proof of safety.
func (lowering *lowering) checkLazyViewReads() error {
	lowering.certifyUntaggedCallableProducers()
	lowering.completeUntaggedRecursiveContracts()
	if checkViewArraysError := lowering.checkViewArrays(); checkViewArraysError != nil {
		return checkViewArraysError
	}
	return lowering.judgeCheckedViewReads(nil)
}

// judgeCheckedViewReads is checkLazyViewReads' rule for each checked read, and emission's
// (unemittableCheckedViewRead): an unsupported contract family or a mutable array field where the
// receiver may hold a viewed allocation, or a read emission can't express. Only, when set, says
// which reads to judge: checkViewWidenedReads judges the reads it marked checked after findCycles
// ran this over the rest.
func (lowering *lowering) judgeCheckedViewReads(only func(ir.Property) bool) error {
	program := lowering.result
	if len(program.ViewOrigins) == 0 {
		return unemittableCheckedViewRead(program, only)
	}
	graph, viewed, unknown := lowering.viewedAllocations(program, true)
	// Wider interfaces and instantiated helpers can give the same member a
	// different checker type id. Field-name fallback retains the refusal until
	// the receiver flow proves it cannot receive a viewed allocation.
	unsupportedFields := map[string]string{}
	mutableArrayFields := map[string]bool{}
	for _, descriptor := range program.ViewContracts {
		for _, field := range descriptor.Fields {
			if mutableViewArrayContract(program, field.Contract, map[ir.ViewContractID]bool{}) {
				mutableArrayFields[field.Name] = true
			}
			if family := program.ViewContracts[field.Contract-1].Unsupported; family != "" {
				unsupportedFields[field.Name] = family
			}
		}
	}
	// demanded is whether receiver may hold a viewed allocation, an unknown reach among them.
	demanded := func(receiver ir.Expression) bool {
		reaches := graph.ReachingAllocations(receiver)
		held := unknown || reaches.Unknown
		for _, site := range reaches.Sites {
			held = held || viewed[site]
		}
		return held
	}
	var refused error
	inspect := func(node any) bool {
		if refused != nil {
			return false
		}
		// A write through the view to a field whose own contract isn't built is NotYet where it's written,
		// wherever its receiver may hold a viewed allocation, as the field's read is: no contract says what
		// its slot may take (#rgrtt32). A widened judgment (only) judges reads alone.
		if write, isWrite := node.(ir.SetProperty); isWrite {
			if only == nil &&
				write.ViewReceiverTypeID != 0 &&
				program.CheckedField(write.ViewReceiverTypeID, write.Name) {
				if why, unbuilt := strings.CutPrefix(
					viewFieldFamily(program, write.ViewReceiverTypeID, write.Name, unsupportedFields),
					unbuiltFieldFamily,
				); unbuilt && demanded(write.Object) {
					refused = &NotYet{Where: lowering.writeSiteWhere(
						write.Site,
					), What: "a write through a checked view to field " +
						write.Name +
						" whose contract isn't built: " +
						why}
					return false
				}
			}
			return true
		}
		var receiver ir.Expression
		var typeId int
		var receiverTypeId int
		var field string
		var where string

		switch read := node.(type) {
		case ir.Property:
			if viewReadOf(program, read) != viewReadChecks || only != nil && !only(read) {
				return true
			}
			if callableProducerViewRefusalError := lowering.callableProducerViewRefusal(
				graph,
				read,
			); callableProducerViewRefusalError != nil {
				refused = callableProducerViewRefusalError
				return false
			}
			receiver, typeId, field, where = read.Object, read.ViewTypeID, read.Name, read.ViewWhere
			receiverTypeId = read.ViewReceiverTypeID

		default:
			return true
		}
		contract := program.ViewContractTypes[typeId]
		family, ownFamily := "", ""
		if contract != 0 {
			family = program.ViewContracts[contract-1].Unsupported
			ownFamily = family
		}
		if receiverContract := program.ViewContractTypes[receiverTypeId]; family == "" && receiverContract != 0 {
			family = program.ViewContracts[receiverContract-1].Unsupported
		}
		if family == "" {
			family = unsupportedFields[field]
		}
		if family == "" {
			return true
		}
		if demanded(receiver) {
			if mutableViewArrayContract(program, contract, map[ir.ViewContractID]bool{}) ||
				contract == 0 && mutableArrayFields[field] {
				refused = &NotYet{Where: where, What: "a checked view of mutable array field " + field}
				return false
			}
			if strings.Contains(family, "array element") {
				refused = &NotYet{
					Where: where,
					What:  "a checked view array field " + field + " whose element contract is not checked yet",
				}
				return false
			}
			if family == intersectionPastDepthBound {
				refused = &NotYet{Where: where, What: "a checked view read of field " + field + " through an " + family}
				return false
			}
			// Only the field's own contract says the field is callable: a family found through its receiver or
			// by its name says nothing of this field, and keeps the refusal below.
			if ownFamily == "callable" {
				refused = &NotYet{Where: where, What: "a callable field " +
					field +
					" read through a checked view, which needs a check at the call (rulings.md:27)"}
				return false
			}
			// A field whose own contract is a class instance asks the read to check the value's class, which
			// stage 0 doesn't build yet: a program that holds a real instance there runs on Node, so it's owed,
			// never refused (#bfvq5hd, Language's u05; the Oct 19 principle).
			if ownFamily == "nominal class" {
				refused = &NotYet{
					Where: where,
					What: "a class instance field " + field + " of class " + program.ViewContracts[contract-1].Name +
						" read through a checked view, which needs a check of the value's class at the read",
				}
				return false
			}
			if why, unbuilt := strings.CutPrefix(family, unbuiltFieldFamily); unbuilt {
				refused = &NotYet{
					Where: where,
					What:  "a checked view read of field " + field + " whose contract isn't built: " + why,
				}
				return false
			}
			refused = &Refused{
				Where: where,
				What:  "checked view read of field " + field + " with unsupported " + family + " contract",
				Fix:   "prove or implement the " + family + " contract before reading this field",
			}
		}
		return true
	}
	walk(program.Main, inspect)
	for _, function := range program.Functions {
		walk(function.Body, inspect)
	}
	if refused != nil {
		return refused
	}
	return unemittableCheckedViewRead(program, only)
}

// viewFieldFamily is the unsupported family of field name in the contract of a receiver of type
// receiverTypeId, or, where that names none, of any contract's field of that name, as a read's
// field-name fallback has it (judgeCheckedViewReads' unsupportedFields).
func viewFieldFamily(program *ir.Program, receiverTypeId int, name string, unsupportedFields map[string]string) string {
	if receiver := program.ViewContractTypes[receiverTypeId]; receiver != 0 {
		for _, field := range program.ViewContracts[receiver-1].Fields {
			if family := program.ViewContracts[field.Contract-1].Unsupported; field.Name == name && family != "" {
				return family
			}
		}
	}
	return unsupportedFields[name]
}

// viewedAllocations is every allocation a view origin can reach, through the
// fields, elements and stores of what it reaches, and whether any reach was
// unknown. throughSpreads also takes a viewed object literal's spread source:
// a read through the view reads the fields that source gave it. A copy of the
// source itself passes false, because a source no cast reached is the type the
// checker says it is, as an honest literal spread into a copy that is later
// cast (snapshot-maybe-number.ts) is.
func (lowering *lowering) viewedAllocations(
	program *ir.Program,
	throughSpreads bool,
) (*allocationFlowGraph, map[int]bool, bool) {
	// Numbering the program's own IR is counted, so a run again of findCycles, whose checkLazyViewReads may
	// number it here, drops what an earlier run numbered (findCyclesFromStart).
	if assignAllocationSites(program) && program == lowering.result {
		lowering.resultSitings++
	}
	graph := lowering.flowGraph(program)
	viewed, unknown := graph.viewedFrom(program.ViewOrigins, throughSpreads)
	return graph, viewed, unknown
}

// viewedFrom is viewedAllocations from the given origins only, on a graph whose program already
// numbers its allocation sites: what one view reaches, where viewedAllocations is what every view
// does (class_accessors.go judges a getter against one view's origin by it).
func (graph *allocationFlowGraph) viewedFrom(origins []ir.Expression, throughSpreads bool) (map[int]bool, bool) {
	return graph.viewedFromNoting(origins, throughSpreads, nil)
}

// viewedFromNoting is viewedFrom, handing note, when it's given, each value whose reach is Unknown and
// so makes the answer Unknown, with its reasons, in the order the walk meets them. A test asks it so a
// program-wide Unknown names its cause (record_slot_views_test.go); viewedFrom gives nil.
func (graph *allocationFlowGraph) viewedFromNoting(
	origins []ir.Expression,
	throughSpreads bool,
	note func(ir.Expression, []string),
) (map[int]bool, bool) {
	viewed := map[int]bool{}
	unknown := false
	queue := []int{}
	// reach is a value's reach, noted when it's Unknown. held is a value a viewed allocation holds: a
	// field, a spread, an element or a store, never an origin.
	reach := func(value ir.Expression, held bool) ir.AllocationSet {
		set := graph.ReachingAllocations(value)
		// A held value whose reach is empty and closes on noReachingAllocation alone reaches no
		// allocation, so it adds no site and leaves the answer known (Runtime's ruling on #y852c3c).
		// Every road in ReachingAllocations that gives up names its own reason: unknownAt's parameter or
		// write (shape_flow.go:130), a local or result with no tracked producer (:134), a recursive
		// projection receiver (:39), the projected reasons (projectedSources, :319 to :366, the receiver's
		// own carried along), and follow's missing expression, untracked allocation source, allocation
		// with no site identity, call with no tracked target, opaque closure and untracked source
		// (view_flow.go). Reasons are a set, deduplicated and sorted, so one reason alone means every leaf
		// was a non-allocation: a constant, undefined or null. A boxed constant element, a Union to
		// viewAggregate, is one.
		if held && len(set.Sites) == 0 && len(set.Reasons) == 1 && set.Reasons[0] == noReachingAllocation {
			return ir.AllocationSet{}
		}
		if set.Unknown && note != nil {
			note(value, set.Reasons)
		}
		return set
	}
	add := func(set ir.AllocationSet) {
		unknown = unknown || set.Unknown
		for _, site := range set.Sites {
			if !viewed[site] {
				viewed[site] = true
				queue = append(queue, site)
			}
		}
	}
	for _, origin := range origins {
		add(reach(origin, false))
	}
	index := graph.projectionIndex()
	for len(queue) != 0 {
		site := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if literal, ok := index.records[site]; ok {
			for _, field := range literal.Fields {
				if viewAggregate(field.Value) {
					add(reach(field.Value, true))
				}
			}
			if throughSpreads && literal.Spread != nil {
				add(reach(literal.Spread, true))
			}
		}
		if literal, ok := index.arrays[site]; ok {
			for _, element := range literal.Elements {
				// A boxed constant element is a Union here, reaches no site (follow's scalar constant case), and
				// reach skips it for its one closing reason.
				if viewAggregate(element) {
					add(reach(element, true))
				}
			}
		}
		for _, values := range index.stores[site] {
			for _, value := range values {
				if viewAggregate(value) {
					add(reach(value, true))
				}
			}
		}
	}
	return viewed, unknown
}

// A checked field read is emitted either through the union adapter, whose contracts are unions,
// fixed tuples and certified callables, or in place as one of the representations the runtime
// checks a slot against. A read that is neither, such as an interface with a length held as a
// union because a string, an array and an object all satisfy it, has no emission, so it stops at
// the read. A method read is the call's to emit, through the adapter, but for an optional field's:
// one is called only where a narrowing's Defined holds it (ir.MethodCallee), and the adapter reads
// a callable optional field no more for a call than for a value, so it stops here as the value's does.
//
// An optional field the shape lacks reads undefined, so it goes through the adapter, and only when
// its declared union holds undefined. A read through ?. reads undefined from an absent receiver
// and checks a present one as any other read, through the adapter or in place. Neither carries a
// callable's recorded signature.
//
// Only, when given and set, limits the judgment to the reads it says yes to (judgeCheckedViewReads).
func unemittableCheckedViewRead(program *ir.Program, only ...func(ir.Property) bool) error {
	judged := func(read ir.Property) bool {
		return len(only) == 0 || only[0] == nil || only[0](read)
	}
	var refused error
	inspect := func(node any) bool {
		if refused != nil {
			return false
		}
		if call, isCall := node.(ir.CallClosure); isCall && call.Optional {
			// object.name?.(...) whose method a checked view reads: the view's real object may hold
			// anything in that slot, a value that isn't a function among them (check 49), and its read
			// has no contract for a callable that may be missing (readUnionViewAt's).
			// ir.MethodCallee, so a narrowed callee's read is judged too and never reaches the emitters'
			// compiler-bug panic for an optional call through a checked view (#6na4x1b).
			if read, _, isMethod := ir.MethodCallee(
				call.Closure,
			); isMethod && read.View != "" && viewReadOf(program, read) == viewReadChecks && judged(read) {
				refused = &NotYet{
					Where: read.ViewWhere,
					What:  "a checked view read of optional field " + read.Name + " of callable type " + read.ViewType,
				}
				return false
			}
			return true
		}
		read, isProperty := node.(ir.Property)
		if !isProperty ||
			read.View == "" ||
			read.Method && !read.Absent ||
			viewReadOf(program, read) != viewReadChecks ||
			!judged(read) {
			return true
		}
		contract := emittedViewContract(program, read)
		if contract > 0 && int(contract) <= len(program.ViewContracts) {
			descriptor := program.ViewContracts[contract-1]
			if descriptor.Kind == ir.ViewUnion ||
				descriptor.FixedTuple ||
				descriptor.Kind == ir.ViewCallable && descriptor.ProducerCertified {
				if (read.Optional || read.Absent) && (descriptor.Of == ir.Closure || read.Of == ir.Closure) {
					refused = &NotYet{Where: read.ViewWhere, What: "a checked view read of optional field " +
						read.Name +
						" of callable type " +
						read.ViewType}
					return false
				}
				if read.Absent && !descriptor.Undefined {
					refused = &NotYet{Where: read.ViewWhere, What: "a checked view read of optional field " +
						read.Name +
						" whose type " +
						read.ViewType +
						" doesn't hold undefined"}
					return false
				}
				return true
			}
		}
		if read.Absent {
			refused = &NotYet{Where: read.ViewWhere, What: "a checked view read of optional field " +
				read.Name +
				" of type " +
				read.ViewType +
				" outside a union view contract"}
			return false
		}
		switch read.Of {
		case ir.Number, ir.Boolean, ir.String, ir.Object, ir.Array, ir.Map:
			return true
		}
		refused = &NotYet{Where: read.ViewWhere, What: "a checked view read of field " +
			read.Name +
			" of type " +
			read.ViewType +
			", which is a " +
			typeName(read.Of) +
			" outside a union view contract"}
		return false
	}
	walk(program.Main, inspect)
	for _, function := range program.Functions {
		walk(function.Body, inspect)
	}
	return refused
}

func viewAggregate(value ir.Expression) bool {
	if value == nil {
		return false
	}
	switch value.Type() {
	case ir.Object, ir.Array, ir.Map, ir.Union, ir.Closure:
		return true
	}
	return false
}
