package lower

import (
	"maps"
	"slices"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
)

type lowering struct {
	unionReferenceReads       []unionReferenceRead
	inspectorRequireKnown     bool // Lazy, immutable program facts; no IR or unit ownership.
	inspectorRequirePresent   bool
	programClassesKnown       bool // programClassesConvert's answer, read once per program.
	programClassesAnswer      bool
	inspectorSkippedContracts map[*ast.Node]int // Skipped AST reads -> unique Panic slots, owned by this IR snapshot.
	bindGetters               map[string]bool   // source getter names, memoized for bind receiver admission
	debug                     bool
	cycleTypes                map[int]*checker.Type // Optional differential-test capture; nil in normal builds.
	// moduleFormat is the module format the build declares (Options.ModuleFormat). A lowering a test
	// builds by hand leaves it ModuleFormatEcmaScript.
	moduleFormat ModuleFormat

	// firstLinkTraps is Options.FirstLinkTraps: a unit that stops lowers as a trap instead
	// (lowering_first_link_traps.go). traps are the rows its traps recorded, in the order met, which the lowering
	// hands back as its program's Traps, and firstLinkSuspect says one of them was a recovered Go panic or
	// an error that's neither a NotYet nor a Refused, either of which may leave lowering's state part
	// written, so each row after it is Suspect.
	firstLinkTraps   bool
	firstLinkSuspect bool
	traps            []ir.Trap
	// firstLinkTrapped is every unit trapped, by its node, and firstLinkStubs the trap each lowers as
	// (lowering_first_link_units.go). signatureTraps is each module function whose signature trapped, by its symbol,
	// with its trap's message, which a reference to it stops naming (signatureTrap).
	firstLinkTrapped map[*ast.Node]bool
	firstLinkStubs   map[*ast.Node]ir.Panic
	signatureTraps   map[*ast.Symbol]string
	// firstLinkMain is where each top-level statement's IR lies in Main (firstLinkStatements), which a
	// whole-program pass's trap stubs, and firstLinkRewriteSkipped says such a pass that rewrites the IR
	// skipped its work past a stop, so each row after it is Suspect (lowering_first_link_passes.go).
	// firstLinkJudgmentAbandoned says a pass that only judges gave up partway, which makes each row after
	// it Suspect the same way (firstLinkJudgmentAbandon), and firstLinkRepeatPassed that a gathered pass passed
	// over a stop it met again, which does too (firstLinkRepeatPassedOver).
	firstLinkMain              map[*ast.Node]firstLinkMainRange
	firstLinkRewriteSkipped    bool
	firstLinkJudgmentAbandoned bool
	firstLinkRepeatPassed      bool
	// firstLinkBudgetRead says the checker's relation budget was read before the first judging pass ran
	// (firstLinkBudgetBaseline), so firstLinkPass reads it from then on, and firstLinkOverflow is
	// RelationOverflow's text once the lowering has seen the budget spent, at that baseline or after a pass
	// (firstLinkBudgetSpent). firstLinkOverflowCheck stands in for RelationOverflow when a test sets it, so a
	// pin plants a spent budget between two runs of a pass; it's nil otherwise.
	firstLinkBudgetRead    bool
	firstLinkOverflow      string
	firstLinkOverflowCheck func() string
	// findCyclesStart is what findCycles' arms write, as its first run in a first-link lowering found it, which
	// each run after it starts from (findCyclesFromStart), and resultSitings how many times allocation sites were
	// numbered into the program's IR by graphFlows and viewedAllocations, so a run again drops what an earlier
	// run numbered (cycles_rerun.go).
	findCyclesStart *findCyclesStart
	resultSitings   int

	// flowDead is every function a flow graph built during lowering took to never run (flowGraph,
	// iterableViewFlowGraph), which checkFlowLiveness holds to that once lowering is done.
	flowDead map[int]bool

	// firstLinkHelperUnits is, in a first-link lowering, the unit whose lowering made each helper, a function with no
	// declaration, by its index (firstLinkNoteHelpers), which a trap stubs once every unit owning it is trapped
	// (lowering_first_link_helpers.go).
	firstLinkHelperUnits map[int]*ast.Node

	// Source-only sites for graph adoption diagnostics; never stored in emitted IR.
	graphDynamicSite *ast.Node
	// graphDecodeSite is the first decodeJson whose value can hold a container, and graphDecodeType
	// the type it decodes, where graphAdoptionBoundary names a decode a graph program can't hold yet.
	graphDecodeSite *ast.Node
	graphDecodeType string
	// graphUnplanned are allocations the graph plan can't hold whole, over elements a graph program could
	// close a cycle through, each with what it is; graphAdoptionBoundary stops the first in a graph
	// program. Only a record's entries is recorded now (unplannedAllocation says why).
	graphUnplanned []graphUnplannedSite
	// graphPairs are the Map entries sites, each with its pair's tuple type, which graphAdoptionBoundary
	// reads when a graph program holds a pair as some other type its plan can't name (#dps0kp6).
	graphPairs []graphPairSite
	// graphNodeArrays are the NodeArray literals, each with its NodeArray type, which
	// graphAdoptionBoundary reads: native construction never adopts one (#djwd1t2, row 3). A site is
	// recorded before its literal lowers, so one whose literal then fails, or that a rolled-back
	// speculative lowering made, stays listed; that can only over-stop, which fails closed.
	graphNodeArrays []graphNodeArraySite
	// graphRecords are the record literals, each with its own record type, which graphTypes reads in a
	// graph program: a record of a type it didn't select never joins a graph region, so one its own
	// values can reach back is a counted node on a cycle (#t5q4prw, #1vb0x5s). Like graphNodeArrays, a
	// site from a literal that then fails stays listed, which can only over-stop.
	graphRecords []graphRecordSite
	// dynamicKeyedSite is the first readonly view read by a run-time key, where
	// checkDynamicKeyedGetters says why a class getter keeps the program from reading by a run-time key.
	dynamicKeyedSite *ast.Node
	reflectKeyedSite *ast.Node
	// spreadAccessorNamesFound is spreadAccessorNames' answer, nil until it's asked (spread_accessor_reads.go).
	spreadAccessorNamesFound map[string]bool
	// spreadAccessorRecords are the reads spreadAccessorRead lowered as main does, which spreadAccessorReads may read
	// by name, and spreadAccessorPlain the read it's lowering as main does, whose branch is skipped.
	spreadAccessorRecords []spreadAccessorRecord
	spreadAccessorPlain   *ast.Node
	// getterDeclarations is each class getter's declaration, by its function (registerAccessor), which
	// checkDynamicKeyedGetters reads.
	getterDeclarations map[int]*ast.Node
	// staticMethodNames names every public static method (never an accessor) any class lowering
	// lowered declares, by its plain name (staticInstance), which viewStaticsAdmitted reads: the run
	// time keeps a static method by index with no name, so its walk can't see one (#24kvb6k).
	staticMethodNames map[string]bool
	// functionNodes is the declaration each function's body was lowered from (lowerBody), by the
	// function's index, so a judgment about what lies inside a declaration reads the source's own
	// nesting (nestedGeneratorWrites). A helper lowering makes with no declaration isn't here.
	functionNodes map[int]*ast.Node
	// classInitializers holds the expression and block roots actually lowered for each non-generic
	// class, including one nested in a generic function or method, which is recorded once by node though
	// it lowers per instance. Unconstructed instance fields and skipped initializers never enter this
	// audit set.
	classInitializers map[*ast.Node]map[*ast.Node]bool
	// slots are what a value is judged against where the checker's contextual type isn't the whole
	// answer (slotType, impliedTarget).
	slots slotTargets
	// voidHolders memoizes holdsVoid: whether a type holds void at a position (#p7t8tmh).
	voidHolders map[*checker.Type]bool
	// constEnumReach is every const enum the program reaches as a value (reachedConstEnums), by its
	// symbol, found once.
	constEnumReach map[*ast.Symbol]bool
	// namespaceValues is every program namespace whose name the program reads as a value, by its
	// symbol, found once before the refusal pass (noteNamespaceValues), and namespaceContainers the
	// global holding each one's object (namespace_value.go).
	namespaceValues     map[*ast.Symbol]bool
	namespaceContainers map[*ast.Symbol]int
	// containerFits is every pair lowering_container_fit.go's walk judged whole, at no depth bound and leaning on
	// no pair still in progress, with its stop or "" (containerPairGoes, #zrnkpdz).
	containerFits map[containerFitPair]string
	// voidBound is, while a generic body instantiated at void is judged, each type parameter bound to
	// void (true) or to a type holding void (false), and genericVoidVerdicts what each judgment found.
	voidBound           map[*checker.Type]bool
	genericVoidVerdicts map[string]error
	// voidMessageMethods are the methods whose bodies voidMethodReads is judging for a message, so a
	// method that reaches itself through this stops there instead of judging itself again.
	voidMessageMethods map[*ast.Node]bool
	// A per-lowering query seam lets tests count actual checker calls without globals.
	// Nil uses checker.GetTypeAtLocation.
	impliedTargetQuery func(*ast.Node) *checker.Type

	librarySpreads      []librarySpread
	wholeObjectCopies   []wholeObjectCopy
	jsonReferenceReads  []jsonReferenceRead
	parallelMoveDemand  map[parallelMoveSite]bool
	hasMovedParallelMap bool
	moveSites           []*ast.Node

	// regexpServedView records whether any relation serves RegExp test through a program view;
	// regexpServedReads holds candidates for the program-wide checkRegExpServedValues judgment.
	regexpServedView  bool
	regexpServedReads []regexpServedRead
	// viewSources is each view's source and target, and viewTypes the checker types a read's view
	// ids name, its receiver's and its field's, so the passes after lowering can judge and name them
	// (lowering_view_widened.go).
	viewSources []viewSource
	viewTypes   map[int]*checker.Type
	// argumentTypes is, at the number an ArgumentTypeIds, InitialTypeId or ArrayTypeId names less one, an
	// argument's checker type and the slot it's passed into, so graphFlows can judge an argument handed to
	// a function value whose targets are Unknown (argumentTypeID, #x490w4a).
	argumentTypes [][]*checker.Type
	// viewSites is every property access, keyed write and named getter of the program's modules, in
	// view's preorder, built once and shared by every lowering a latent run makes (lowering_view_sites.go,
	// #q1hyhzc).
	// checkedFieldWrites counts, by field name, the CheckedFields keys markCheckedField added;
	// viewSiteSeen is a name's count when view last judged its accesses, and viewSiteTrue the accesses
	// it found checked, which stay checked since keys only grow. viewSiteJudged is the refusal
	// judgeViewAccess gave a checked access, nil for none, kept where no substitution is in force, so a
	// later walk reads it instead of judging the access again (viewWalkIndexed, #715zjph).
	viewSites          *viewSiteIndex
	checkedFieldWrites map[string]int
	viewSiteSeen       map[string]int
	viewSiteTrue       map[*ast.Node]bool
	viewSiteJudged     map[*ast.Node]error
	// checkedFieldRecordFree says, per CheckedFields key markCheckedField added, whether every view that
	// registered it was one no record can be read through (viewRecordFree): true while each was, false
	// once one wasn't, absent for a key added another way. checkRecordGuardedReads stops a read only on a
	// key that isn't (#5d9y3rs). viewContractTargets is each type viewContract was asked to describe, by
	// id, so a view's walk can name the types its contracts stand for.
	checkedFieldRecordFree map[string]bool
	viewContractTargets    map[int]*checker.Type
	// placeholderSlots is notePlaceholderSlots' answer by checker and program, shared by every lowering a
	// latent run makes; production leaves it nil, and each lowering walks (lowering_placeholder.go, #6xt6p1f).
	placeholderSlots *placeholderSlotCache
	// viewedElements is walkViewedElements' answer by checker and program, shared by every lowering a latent
	// run makes; production leaves it nil, and each lowering walks (viewed_elements_cache.go, #hjspb3b).
	viewedElements *viewedElementsCache
	// inheritance is walkInheritance's answer by checker and program, shared by every lowering a latent run
	// makes; production leaves it nil, and each lowering walks (inheritance_cache.go, #hjspb3b).
	inheritance *inheritanceCache
	// accessorNamesHeld is walkAccessorNames' answer by program, shared by every lowering a latent run makes;
	// production leaves it nil, and each lowering walks (accessor_names_cache.go, #hjspb3b). accessorNames,
	// below, is the answer this lowering holds.
	accessorNamesHeld *accessorNamesCache
	// expansiveGenericsHeld is walkExpansiveGenerics' stop by checker and program, shared by every lowering a latent
	// run makes; production leaves it nil, and each lowering walks (expansive_generics_cache.go, #bmqm0k1). It's
	// Held because expansiveGenerics is the method that reads it.
	expansiveGenericsHeld *expansiveGenericsCache
	// overloadCheckCalls holds every overload result check function (overloadResultCheck), whose call is
	// where its value enters a view (checkViewWidenedReads).
	overloadCheckCalls map[int]bool
	// narrowOverloads memoizes narrowOverload; overloadCalls holds each call to a narrow overload the
	// lowering lowered, true once overloadResultCheck settled it, which checkOverloadResults reads after
	// lowering (lowering_overload_result_check.go, #z5d0jye).
	narrowOverloads map[*ast.Node]bool
	overloadCalls   map[*ast.Node]bool
	// overloadCertificates holds, for each overload judged, whether censusOverload accepted it by
	// certificate A, B or D, whose calls overloadCertificateCall holds to a direct entry
	// (overload_certificate_array.go, lowering_overload_certificate_map.go, #5fws6q8, and
	// lowering_overload_certificate_filter.go, #4z7y6pq).
	overloadCertificates map[*ast.Node]bool
	// overloadNodeTests holds, for each overload judged, whether censusOverload accepted it by the
	// node-test proof, whose direct calls overloadNodeTestCall judges one by one
	// (lowering_overload_parse_tree_node.go, #0kkpw2e).
	overloadNodeTests map[*ast.Node]bool
	// overloadGuardedArrays holds, for each overload judged, whether censusOverload accepted it by the
	// guarded-array certificate, whose direct calls overloadGuardedArrayCall judges one by one, and
	// overloadGuardedViews what that judgment reads of the whole program, collected once
	// (overload_certificate_visit_nodes.go, #ytagqs5).
	overloadGuardedArrays map[*ast.Node]bool
	overloadGuardedViews  *overloadGuardedViews
	// overloadGuardedReads is road B's read key, collected once (overload_certificate_visit_nodes_reads.go).
	overloadGuardedReads *overloadGuardedReadKey
	// overloadGuardedFullReads are its reads checked by a whole contract, which finishAccessors judges for
	// getters (refuseOverloadGuardedGetters).
	overloadGuardedFullReads []overloadGuardedFullRead
	// overloadVerdicts holds, for each overload of a function declaration's set the census judged, its
	// verdict: censusOverload's Refused or NotYet, or nil when it's served. A set's implementation is keyed
	// too, always nil, once its set is judged (censusOverloads, #4czdn4q).
	overloadVerdicts map[*ast.Node]error
	// overloadVerdictCalls holds each call, new or tagged template overloadCallVerdict let through to an
	// overload of a function declaration's set, which checkOverloadVerdictCalls reads after lowering.
	overloadVerdictCalls map[*ast.Node]bool
	// predicateParametersAdmitted holds each predicate parameter predicateArgumentProof admitted for its
	// checked closure, and predicateParametersBuilt each one lowering passed as that closure, which
	// checkCheckedPredicateParameters holds alike once lowering is done (lowering_predicate_parameter_value.go).
	predicateParametersAdmitted map[*ast.Node]bool
	predicateParametersBuilt    map[*ast.Node]bool
	// optionalPresenceReads are the presence tests of an optional member lowering read off its slot,
	// judged by what their receivers may hold once the program is lowered (lowering_optional_member_presence.go).
	optionalPresenceReads []optionalPresenceRead
	// dispatchedPresenceReads are the presence reads finishAccessors made a dispatcher's call, each with the
	// key the read had before the dispatcher's fallback zeroed it and what its receiver may hold, read
	// there from the reach and owners the dispatch was decided by (lowering_optional_member_presence.go). It holds
	// plain values, never the graph, so the latent census copies it as it copies any lowering field.
	dispatchedPresenceReads []dispatchedPresenceRead
	// dispatchedReads are the field reads finishAccessors made a dispatcher's call, each as lowering made it,
	// its view fields and receiver whole, which the dispatcher's fallback zeroed: checkViewWidenedReads weighs
	// them as it weighs a read that stayed a Property (#3jj9dzg).
	dispatchedReads []ir.Property
	// hostMemberWrites are the writes to a method a program's interface or type literal declares, each
	// with main's stop for it, which lowering stores as fields and checkHostMemberWrites judges once
	// lowering is done (host_member_write.go).
	hostMemberWrites []hostMemberWrite
	// hostMemberJudged says checkHostMemberWrites has run, so a stop after it is the program's own
	// (hostMemberPending).
	hostMemberJudged bool
	// hostMemberValues are the reads of such a method as a value, each with main's stop for it, which
	// lowering reads as fields and checkHostMemberValues judges with the writes (host_member_value.go).
	hostMemberValues []hostMemberValue
	// hostMemberThroughs is the thisArg of each .call of such a value lowering made, as it lowered it, by
	// the call, which checkHostMemberValues holds to the literal the value was read off (host_member_value.go).
	hostMemberThroughs map[*ast.Node]ir.Expression
	// hostMemberFirst is the first stop deferred, a write's or a value read's: main's stop, which a
	// lowering that stops before they're judged gives back (hostMemberPending).
	hostMemberFirst error
	// sourceSlotWrites are the writes of an object field through a checked view, each with the type
	// it writes, which certifySourceSlots holds every read of the field's name to once lowering is
	// done, and sourceSlotsJudged says it has, so a write found after that keeps its stop
	// (lowering_source_slot_certificate.go, #2msw6t8).
	sourceSlotWrites  []sourceSlotWrite
	sourceSlotsJudged bool
	// sourceSlotPending are the plain writes to a checked field that may hold undefined or null, each with Rule
	// C's NotYet for it, in the view walk's order, which recordSourceSlotWrite holds instead of stopping there,
	// and loweredStatements every expression statement lowering began to lower (statement): once lowering is
	// done, checkSourceSlotPending gives back the first held stop whose statement was lowered (#5qx6qv4).
	sourceSlotPending []sourceSlotPendingStop
	loweredStatements map[*ast.Node]bool
	// relationViews are the relations rule 3300 let cross as a checked view (rulings.md:72, #0b9xqhh), by
	// the node whose lowered value enters the slot, recorded before lowering and never deleted, and
	// relationViewsTaken the nodes some lowering viewed, which checkRelationViewsTaken holds every entry
	// to once lowering is done (lowering_relation_views.go).
	relationViews      map[*ast.Node]relationView
	relationViewsTaken map[*ast.Node]bool
	// relationContainerOrigins are the arrays a relation view views as a readonly array (rulings.md:72's
	// containers), each where its value enters the view, whose elements checkViewArrays holds every
	// Object.keys, values and entries operand away from.
	relationContainerOrigins []ir.Expression
	// narrowedReads are, for each local, the types the checker narrowed a read of it to, and
	// narrowedFields the types it narrowed a field read to: where a predicate's view takes its
	// value (lowering_view_widened.go).
	narrowedReads  map[int]map[int]*checker.Type
	narrowedFields []*checker.Type
	// iterableViews are the for-ofs over an Iterable<T> or IterableIterator<T> slot lowered as a
	// collection's iterator, each proven by checkIterableViews once every call is in
	// (lowering_iterable_views.go).
	iterableViews []iterableView
	// handNext is the callee of the hand-driven `x.next()` callClosure is lowering, which property
	// lets past its library-member guard (handDrivenNext); nil otherwise.
	handNext *ast.Node
	// nestedCallee is the bare callee of the call callClosure is lowering, which nestedReference lets
	// past its overload-set stop, since that call resolves to the overload and is checked; nil
	// otherwise (#z5d0jye).
	nestedCallee *ast.Node

	// optionalReceiverCall identifies the call whose receiver optionalIntrinsic guards.
	optionalReceiverCall *ast.Node
	// optionalReceiverBinding is scoped to the builtin of that call, never carried.
	optionalReceiverBinding optionalReceiverBinding
	// optionalChains are the optional chains optionalChain is guarding, innermost last, each held only
	// while its steps lower (lowering_optional_chain.go).
	optionalChains []optionalChainBinding
	// generatorArguments are the generators' calls handed into an Iterable<T> parameter, by
	// IterableOf's Site (iterableOfGenerator), which checkIterableViews proves.
	generatorArguments []generatorArgument
	// collectionViewForEaches are the forEach calls through a collection view parameter, by their
	// node and the function each is lowered into, what each one's callback is
	// (noteCollectionViewForEach), which checkCollectionViews reads.
	collectionViewForEaches map[collectionViewForEachSite]collectionViewForEach
	// inPlaceGenerators is the function each generator written in place lowered to, by its expression
	// and the function it's written in (inPlaceGenerator). It is this lowering's, never global: the
	// latent census and a relower each build a fresh lowering.
	inPlaceGenerators map[inPlaceGeneratorKey]int
	// storedGenerators is the generator function whose call each stored generator's local holds, by
	// the local (storedGenerator, #qk8rztp S2c-4-1), so its one read is lowered as a move.
	storedGenerators map[int]int

	programPlan          *programMembership
	programDiscovery     bool
	programCandidates    map[*checker.Type]*ast.Node
	entry                *ast.SourceFile
	asyncSites           []*ast.Node
	stringSites          []*ast.Node
	asyncPayloadFailures []error

	// V2 retains exact logical producer types for union member certification.
	untaggedCallableTargets map[ir.ViewContractId]*checker.Type
	// elementKey is which element reads a checked view's element check is built for (view_arrays.go).
	// Nil, in a lowering a test builds by hand, checks every read.
	elementKey *viewElementKey
	// rangeArrays is the program bit, that some interface it declares may have the NodeArray layout, once
	// rangeArraysKnown; rangeShapes memoizes rangeShape per type, and rangeUnionsHeld is whether any type was
	// held as a range type's Union (lowering_range_types.go). rangeFields, once rangeFieldsKnown, is each field name a
	// value held as a range type's Union may be read by, and rangeFieldsAny that a field of unknown name may be
	// one (range_unions.go).
	rangeArrays, rangeArraysKnown bool
	rangeShapes                   map[*checker.Type]bool
	rangeUnionsHeld               bool
	rangeFields                   map[string]bool
	rangeFieldsKnown              bool
	rangeFieldsAny                bool
	// objectIntersections are the intersections objectIntersection is proving, each at its depth on the
	// walk's path, so a field that holds one of them again ends there.
	objectIntersections map[*checker.Type]int
	// objectIntersectionVerdicts is objectIntersection's answer per intersection and type mapper, kept once
	// it's settled (#vp9f4yd): a failure always, a success once its walk leaned on no intersection still
	// being proven above it. objectIntersectionLow is the shallowest depth such a lean reached, for the
	// walk in progress.
	objectIntersectionVerdicts map[objectIntersectionKey]objectIntersectionVerdict
	objectIntersectionLow      int
	// objectIntersectionProvisional is each success whose walk leaned on a walk still in progress, by the
	// depth it leans on, and objectIntersectionPending the same answers in the order they were made, so the
	// walk they lean on settles or drops them when it finishes (objectIntersectionSettle, #abmdp8b). Both are
	// empty whenever no intersection is being proven.
	objectIntersectionProvisional map[objectIntersectionKey]int
	objectIntersectionPending     []objectIntersectionKey
	// objectIntersectionReference, set only by a test, makes objectIntersection walk with no kept answer.
	objectIntersectionReference *objectIntersectionReferenceWalk
	// elementFits is elementsHeldOtherwise's walk answered once per value type and slot type, so
	// judging every value handed to a slot costs each pair once (lowering_element_fit.go).
	elementFits map[elementFitKey]*elementMismatch
	// fieldFitFresh is set while elementsHeldOtherwise walks a value whose every object is made right there
	// (freshObjectValue), so fieldsSeenAs leaves its scalar fields to their own slots.
	fieldFitFresh bool
	// intersectionViewDepth is how many intersections' view contracts are being built, each inside
	// a field of the one before (lowering_view_lazy.go's intersectionViewDepthBound).
	intersectionViewDepth int

	program          *load.Program
	checker          *checker.Checker
	result           *ir.Program
	sourceIdentities map[*ast.Node]ir.SourceIdentity
	sourceModules    map[*ast.SourceFile]string
	// typeStrings is each type's TypeToString, held for the lowering (typeString).
	typeStrings map[*checker.Type]string
	// numericEnums is numericEnum's answer per enum symbol, and numericEnumWalks how many times it was computed.
	numericEnums     map[*ast.Symbol]bool
	numericEnumWalks int
	// numericKeyTables is numericKeyTableClosed's answer per const binding of a literal with numeric computed keys,
	// and numericKeyTableWalks how many times the program was walked for one (lowering_numeric_keys.go).
	numericKeyTables     map[*ast.Symbol]bool
	numericKeyTableWalks int
	// predicateProofs is every type predicate's proof, run once per verifier mode (lowering_predicates_proof.go).
	predicateProofs *predicateProofs

	// foreignFunctions are the functions Apple calls lower to, by class, selector and call shape
	// (lowering_foreign.go).
	foreignFunctions map[string]int

	// foreignDelegates are the Objective-C classes made for the program's classes handed to Apple, by
	// instantiation (lowering_foreign_delegate.go).
	foreignDelegates map[*instance]*ir.Delegate

	// delegateHolds are the delegates handed to Apple, each with what holds it from then on, which
	// the cycle finder holds to the same rule as a field (cycle_finder.go).
	delegateHolds []delegateHold

	// appleTypes are the classes and protocols the program's binding files declare, by Objective-C
	// name, and appleHanded the types of the closures the program hands Apple as blocks and actions:
	// what the cycle finder follows into when an Apple object may hold one (cycle_finder.go).
	appleTypes  map[string]*checker.Type
	appleHanded []*checker.Type

	// cyclicModules keeps unresolved reads checked throughout a cyclic graph.
	cyclicModules     bool
	provenModuleReads map[*ast.Node]bool
	// moduleOrdered is moduleOrder's held answer, and moduleOrders how many times it was computed.
	moduleOrdered *moduleOrdering
	moduleOrders  int
	// assignedSymbols is every symbol an identifier in the program assigns to (lowering_predicates.go's
	// assignedSymbol).
	assignedSymbols map[*ast.Symbol]bool
	// writtenAccessorNames is every name a getter or setter in the program has, "" for a computed one
	// (lowering_enum_tag_flow.go's accessorName). accessorNames below holds getters alone.
	writtenAccessorNames map[string]bool
	// narrowedCheckedViewsDone holds each declared type and member pair the swing or the narrowed-arm floor
	// registered a view for (narrowedCheckedViews), so a pair registers once. A pair whose view failed isn't held, so
	// each site asks again.
	narrowedCheckedViewsDone map[narrowedCheckedViewKey]bool
	// closedKindAnswers is closedKinds' answer by type and field, and closedKindDeclared and closedKindBuilt
	// the program's declared types and build sites it judges each type against, found once; closedKindNewOnly
	// is each function declaration with a declared this, and whether every use of it is a new callee or a
	// cast to any; closedKindEverywhere is every declared type in every file the program holds, its
	// declaration files included, and closedKindFits each closedKindSourcesFit answer
	// (lowering_enum_tag_closed_kind.go).
	closedKindAnswers    map[closedKindKey]closedKindAnswer
	closedKindDeclared   []closedKindSite
	closedKindBuilt      []closedKindSite
	closedKindNewOnly    map[*ast.Symbol]bool
	closedKindEverywhere []closedKindSite
	closedKindFits       map[closedKindFitKey]bool
	// functionConstructorScan is the program's admitted allocator getter roads, found once, each function
	// constructor among them built where a new first needs it; functionConstructorNews is each new lowered with
	// a function constructor among its candidates, and anyRoads each stop an admitted road deferred, all judged
	// once lowering is done (checkFunctionConstructorRoads, #837zjkt).
	functionConstructorScan *allocatorRoads
	functionConstructorNews []functionConstructorNew
	anyRoads                []anyRoad
	// dispatchCastScan is the program's dispatch lookups under ruling 17, found once: each admitted one and each
	// declined candidate's reason, by its assertion (lowering_dispatch_cast.go).
	dispatchCastScan *dispatchCastRoads
	// kindTagCarriers is every declared type carrying a literal on a tag field, by the field and the literal's
	// runtime value, and kindTagFields the fields it holds (lowering_cast_kind_union_writes.go, #b5w3ycg head 2).
	kindTagCarriers map[string][]*checker.Type
	kindTagFields   map[string]bool
	// arrayStoredNames is every property name a type stored as an array can have, found once, the first time
	// Array.isArray meets a plain object arm (lowering_library_array_predicate.go, #s8gy89r).
	arrayStoredNames map[string]bool
	// arrayStoredIndex is whether a type stored as an array in the closed world has an index signature other than a
	// number's, found by the same walk, at the same time (arrayExcludedIndexArm, #gcec0bx).
	arrayStoredIndex bool
	// arrayArmSites are the tests lowering built whose array brand decides an arm arrayExcludedArm or
	// arrayExcludedIndexArm admitted, which checkArrayArmViews holds against every checked view once lowering is done
	// (lowering_library_array_predicate.go).
	arrayArmSites []arrayArmSite
	// closureSpreadSites are the calls with a spread through a function value callClosure made, which
	// checkClosureSpreadLayouts judges against every target their layouts pack for once FunctionTypeTargets
	// is filled (lowering_arguments_length.go, #wzr4atz).
	closureSpreadSites []closureSpreadSite
	// slotWrites is each write admitted only where every allocation reaching it holds a slot for its field,
	// judged once lowering is done (checkSlotWrites), slotWritesKept each kept, by its fields but its proof
	// (recordSlotWrite), and builtTypes the type each object literal is built at, by the id of its own type, its
	// GraphTypes' first (noteBuiltType).
	slotWrites     []slotWrite
	slotWritesKept map[slotWrite]bool
	builtTypes     map[int]builtType
	// enumerationReachSites are the enumerations the accessor guard admitted beside an accessor, each with the
	// read types it asked by, which checkEnumerationReachViews holds against every checked view once lowering is
	// done (enumeration_accessor_reach.go, #1atvfp5).
	enumerationReachSites []enumerationReachSite
	// crossFunctionWrites holds the first write to each binding from outside its own function.
	crossFunctionWrites map[*ast.Symbol]*ast.Node
	// propertyWrites is every property write in the program, by what it can reach (lowering_narrowed_nullish.go).
	propertyWrites *propertyWrites
	// topLevelOnlyFunctions is calledOnlyFromTopLevel's answer for each function declaration asked
	// about (lowering_narrowed_nullish.go).
	topLevelOnlyFunctions map[*ast.Node]bool

	// predicateFalse is the false-direction walk's switch and memo (predicate_false_flow.go).
	predicateFalse *predicateFalseFlow

	// refusal is what refuse's per-node rules leave for one another (refusal_rules.go).
	refusal refusalPass

	// strings indexes result.Strings, so a constant used twice is stored once.
	strings map[string]int

	// locals maps each variable's symbol to its index in result.Locals.
	locals map[*ast.Symbol]int

	// functions maps each function declaration's symbol to its index in result.Functions.
	functions map[*ast.Symbol]int

	// function is the function being lowered, or nil for the module's top level.
	function *ir.Function

	// this is the local this is in a method or constructor, or -1.
	this int

	// functionIndex is the function being lowered, -1 for the module's top level, and closures the
	// closures being lowered, outermost first, each inside the one before.
	functionIndex int
	closures      []int

	// classes maps each module class's symbol to its declaration, and instances each instantiation
	// already lowered (lowering_class.go).
	// omittedOptionals names every optional property some producer leaves out, by name: a contextually
	// typed object literal, or any type a decodeJson schema reaches. That object has no slot for it, and
	// a view of it through any type naming the field reaches the same object (lowering_class.go's
	// absentOptionalWrite).
	omittedOptionals map[string]bool
	// A concrete class layout can omit a merged field whose type has no storage, or whose slot could
	// point onward (mergedLeaf): each class's omitted names, with the words a read or write of one stops in.
	missingMergedSlots map[int]map[string]string
	classes            map[*ast.Symbol]*ast.Node
	statics            map[*ast.Symbol]*instance
	staticGlobals      map[*ast.Symbol]int
	instances          map[string]*instance
	derivedAncestors   map[*ast.Symbol]bool
	optionalClasses    *optionalClassHierarchy

	// privateOwners numbers each class that declares a private name, in the order first met, to
	// qualify its private members' names (privateName).
	privateOwners map[*ast.Node]int

	// instance is the class instantiation being lowered, if any.
	instance *instance

	// substitution is what each type parameter stands for in the instantiation being lowered.
	substitution map[*checker.Type]ir.Type

	// unlowerable is the first construct found not lowerable somewhere that can't return an error, and
	// firstLinkUnlowerables, in a first-link lowering, every one, in the order met (holdUnlowerable).
	unlowerable           error
	firstLinkUnlowerables []error

	// alwaysUndefined are parameters that only ever receive undefined, whatever the checker calls
	// their type: the first of an Array.from callback's (lowering_from.go). Each is a reference that's always
	// missing.
	alwaysUndefined map[*ast.Symbol]bool

	// signed are the functions whose signatures are written and whose bodies aren't lowered yet, by
	// index, each with what its body still needs (signature).
	signed map[int]signed

	// forwarders are the globals holding the function values made for module functions read as values,
	// by the function each forwards to, and forwarderValues the declarations that make them, which run
	// before anything else (functionValue).
	forwarders      map[int]int
	forwarderValues []ir.Statement

	// neverRest is the identity-marker proof's reference index and answers, and each proven function's
	// marker, made the first time it's asked for (lowering_never_rest_marker.go).
	neverRest *neverRestMarks

	// dictionaryViewUses is the dictionary view's use test's answers, by cast and by declaration, made the first
	// time it's asked for (lowering_cast_dictionary_view.go).
	dictionaryViewUses *dictionaryViewMemo

	// unsetUntil is where, in the constructor being lowered, its last assignment of a field without an
	// initializer ends: before it, this is only for reading and writing fields (useOfThis).
	unsetUntil int

	// generics maps each generic module function's symbol to its declaration, and genericInstances
	// each instantiation already lowered to its function (lowering_generic.go). genericDepth counts the
	// instantiations being lowered inside one another.
	generics              map[*ast.Symbol]*ast.Node
	genericInstances      map[string]int
	classGenericInstances map[string]map[string]int
	genericDepth          int

	// caught are the variables a catch binds, each always an Error; tries are the try statements
	// lowered (lowering_exceptions.go).
	caught map[*ast.Symbol]bool
	tries  []tryRecord

	// initializing is the variables whose initializers are being lowered, by where each is declared.
	initializing map[int]*ast.Node

	// nodeHostViews remembers each value type and view nodeHostViewAt has judged, and
	// nodeHostHolders which types may hold a host object (library_node.go).
	nodeHostViews   map[nodeHostViewKey]string
	nodeHostHolders map[*checker.Type]bool

	// hostBindingViewTypes, once hostBindingViewsKnown, is each Provided host binding's declared type's
	// symbol by its model export's type, which nodeHostObject judges it as (lowering_host_bindings.go).
	hostBindingViewTypes  map[*ast.Symbol]*checker.Type
	hostBindingViewsKnown bool

	// For the cycle finder (cycle_finder.go): the checker's type of each local, and where it's declared;
	// every function value made, with its type; and the class type being instantiated, for this.
	localTypes     map[int]*checker.Type
	localAlso      map[int][]*checker.Type
	localNodes     map[int]*ast.Node
	closureRecords []closureRecord
	classType      *checker.Type
	classNode      *ast.Node // The name identifier, declaration.Name(); Parent is the class declaration.

	// entriesRecords is each object literal's entriesRecordLiteral answer, and entriesProgramRecords, once
	// entriesProgramRecordsKnown, entriesProgramHasRecords' (lowering_entries_records.go).
	entriesRecords             map[*ast.Node]bool
	entriesProgramRecords      bool
	entriesProgramRecordsKnown bool
	// ownAnswerValues, once ownAnswerValuesKnown, is each type a call, new, property or element read in the
	// program has that libraryObjectOwnAnswer names, a match's groups aside, with that name, first seen first
	// (prototypeHazard, #v414yhr).
	ownAnswerValues      []ownAnswerValue
	ownAnswerValuesKnown bool
	// entriesRecordTypes, once entriesRecordTypesKnown, are the types the program's records are held
	// as, and recordGuardedReads the union and maybe field reads admitted beside them, each checked
	// again once every view is registered (lowering_entries_records.go). emptyObject, once emptyObjectKnown, is
	// the type `{}`, every record's implicit source (recordEmptyObject).
	entriesRecordTypes      []*checker.Type
	entriesRecordTypesKnown bool
	recordGuardedReads      []recordGuardedRead
	emptyObject             *checker.Type
	emptyObjectKnown        bool
	// mergedClassTypes, once mergedClassTypesKnown, are the instance types of the program's classes
	// merged with an interface, and plainAsked each receiver id plainReceiver has judged
	// (lowering_entries_records.go, #9jnjwrw).
	mergedClassTypes      []*checker.Type
	mergedClassTypesKnown bool
	plainAsked            map[int]bool

	// typeMapper is what the type parameters of the instantiation being lowered, and of those it's
	// inside, stand for; instantiated is every class type an instantiation was made for (lowering_instantiate.go).
	typeMapper   *typeMapper
	instantiated []*checker.Type

	// declaredKeys is set while recordDeclaredKeyRefusal judges an .a module's views, where widened
	// holds a declared property invariant against an index signature (lowering_records_declared_keys.go).
	declaredKeys bool

	// droppedContractsRead is set while recordStorageView, or the optional-widening rule, judges a .ts
	// module's view, where a record seen as a record may drop or add a named contract the reads hold
	// (droppedContractRead and addedContractRead, lowering_records_named.go).
	droppedContractsRead bool

	// readonlyKinds is what the program's first view site into each readonly string-index type put there,
	// a record or a fixed object (lowering_records_readonly.go), and readonlyDeciding is set while it's walked.
	readonlyKinds    map[*checker.Type]readonlyDecision
	readonlyDeciding bool

	// looseInits is every literal field, element or entry lowering made into a slot typed unknown or
	// object, judged by the loose-slot stop (loose_slots.go).
	looseInits []looseInit

	// writeSites is every write into a slot lowering made, by its IR node's Site less one (lowering_fresh.go).
	writeSites       []writeSite
	accessorCaptures []accessorCapture
	accessorNames    map[string]bool
	// contractGetters is each view's getters of a contract field's name, judged by reach in
	// finishAccessors (lowering_class_accessors.go).
	contractGetters                      []contractGetters
	callbackReadProofs                   map[*ast.Node][]overloadCallbackReadProof
	callbackReadUses                     []overloadCallbackReadProof
	callbackActivated                    map[*ast.Node]bool
	callbackSliceKnown, callbackOwnSlice bool

	// spreadSources is the type each object literal's spread sees its source as, by the literal's
	// SpreadSite less one, and classHolders each class's instance type by its one-based index, the
	// two sides of the assignability spreadGetters asks (lowering_class_accessors.go). spreadNodes is each spread
	// itself by the same index, where a SpreadWith literal's accessor stop is said (spreadAccessorClass).
	spreadSources []*checker.Type
	spreadNodes   []*ast.Node
	classHolders  map[int]*checker.Type
	weakHeapReads []weakHeapRead
	// genericSpreadSites are the SpreadSites of the spreads whose source the checker types with a type
	// parameter, or with a type that may hide a program class's instance, each with how a stop names its
	// copy, and prototypeMemberUses the class method calls and presence tests lowering made on a
	// receiver other than this, which checkGenericSpreadCopyReads judges (lowering_generic_spread_copy_reads.go).
	genericSpreadSites  map[int]string
	prototypeMemberUses []prototypeMemberUse

	// spreadWithCopied is spreadCopiedGetters' copied for SpreadWith literals alone: each getter name one may
	// leave out of its copy, with the class holding it (spreadWithSourceGetter).
	spreadWithCopied map[string]string

	// toPrimitive is the program's to_string_hint helper plus one, or zero before a String of a union
	// that may hold an object needs it (lowering_to_primitive.go).
	toPrimitive int

	// keptBufferUnionView is set when a keeping walk met a nodeBufferUnion seen as another type at some
	// depth (nodeBufferUnionSeenAs), so valueSlotKeeps can stop it with the Buffer words.
	keptBufferUnionView bool
}

// relationOverflowStop is the stop of a program whose checker holds an overflowed relation, overflow being
// RelationOverflow's text: lowerCheckedWithCycleTypes' after any lowering, and a first-link lowering's at its
// baseline (firstLinkBudgetBaseline). It's here, past the lowering's fields, since the latent census' overlay
// cuts the pipeline above them out whole, and its census reads these words from this file.
func (lowering *lowering) relationOverflowStop(overflow string) *NotYet {
	return &NotYet{
		Where: lowering.result.Source,
		What:  "a type relation the checker gave up on as too complex, whose answer lowering read (" + overflow + ")",
	}
}

// noteAccessorNames fills accessorNames once a lowering: a copy of the cached answer where this lowering has a
// cache, else its own walk (walkAccessorNames). It needs no guard, as collectViewedElements'
// viewedElementsFresh is: the walk reads nothing of the lowering's, and writes accessorNames alone, whole, which
// a hit replaces as the walk would (#hjspb3b).
func (lowering *lowering) noteAccessorNames(modules []*ast.SourceFile) {
	if lowering.accessorNamesHeld == nil {
		lowering.walkAccessorNames(modules)
		return
	}
	key := accessorNamesKey{program: lowering.program}
	if answer, found := lowering.accessorNamesHeld.answers[key]; found && slices.Equal(answer.modules, modules) {
		if accessorNamesCompare.Load() {
			lowering.accessorNamesCompared(answer)
		}
		// A clone, since a lowering holds its own map and every later lowering's copy comes from this one
		// (#hjspb3b).
		lowering.accessorNames = maps.Clone(answer.accessorNames)
		return
	}
	lowering.walkAccessorNames(modules)
	if lowering.accessorNamesHeld.answers == nil {
		lowering.accessorNamesHeld.answers = map[accessorNamesKey]accessorNamesAnswer{}
	}
	// Other modules for the same program replace the held answer, as another entry replaces moduleOrder's
	// (#hjspb3b).
	lowering.accessorNamesHeld.answers[key] = accessorNamesAnswer{
		modules:       slices.Clone(modules),
		accessorNames: maps.Clone(lowering.accessorNames),
	}
}

// accessorNamesCompared walks the program on a scratch copy of this lowering beside an answer taken from the
// cache, and panics where the walk's accessorNames isn't the cached one. The walk gives the copy a map of its
// own, so this lowering goes on from the cached answer, as it would without the comparison (#hjspb3b).
func (lowering *lowering) accessorNamesCompared(answer accessorNamesAnswer) {
	scratch := *lowering
	scratch.walkAccessorNames(answer.modules)
	if !maps.Equal(answer.accessorNames, scratch.accessorNames) {
		// Invariant: walkAccessorNames reads only the modules' syntax, and the answer holds the modules its walk read.
		panic(
			"accessor names comparison (#hjspb3b): the cached answer for this program isn't a fresh walk's; " +
				"accessorNames: only cached " +
				accessorNamesOnly(answer.accessorNames, scratch.accessorNames) +
				", only fresh " +
				accessorNamesOnly(scratch.accessorNames, answer.accessorNames),
		)
	}
}

// brandMintOf is the mint a cast of operand makes, or nil when it isn't one: a target phantomExtension
// calls a phantom extension of its base, and a source that relates to that base.
func (lowering *lowering) brandMintOf(operand *ast.Node, source, target *checker.Type) *brandMint {
	// The innermost value is what's judged, so one typed any or unknown has nothing to judge.
	if source.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown) != 0 {
		return nil
	}
	base, members := lowering.phantomExtension(target)
	if base == nil {
		return nil
	}
	if !lowering.checker.IsTypeAssignableTo(source, base) || !lowering.castAssignableAt(operand, source, base) {
		return nil
	}
	return &brandMint{base: base, members: members}
}

// phantomExtension is the one judgement of a phantom extension (#gb0fqaa): an interface that extends
// exactly one base and adds nothing to it but members phantomBrandMember calls phantom. It's target's
// base, instantiated as target is, and the members it adds, or nil when target isn't one. A mint
// (brandMintOf) adds a source relation to it, and unbranded reads a value of target as its base.
func (lowering *lowering) phantomExtension(target *checker.Type) (*checker.Type, []string) {
	if target.Flags()&checker.TypeFlagsObject == 0 || isClassInstance(target) {
		return nil, nil
	}
	declared := target
	var arguments []*checker.Type
	if target.ObjectFlags()&checker.ObjectFlagsReference != 0 && target.Target() != nil {
		declared = target.Target()
		arguments = lowering.checker.GetTypeArguments(target)
	}
	if declared.ObjectFlags()&checker.ObjectFlagsInterface == 0 || declared.AsInterfaceType() == nil {
		return nil, nil
	}
	bases := checker.Checker_getBaseTypes(lowering.checker, declared)
	if len(bases) != 1 {
		// Several bases, or none, would need a relation per base; a brand tsc writes extends one.
		return nil, nil
	}
	base := bases[0]
	if parameters := declared.AsInterfaceType().TypeParameters(); len(parameters) > 0 {
		if len(arguments) < len(parameters) {
			return nil, nil
		}
		base = instantiateType(lowering.checker, base, newTypeMapper(parameters, arguments[:len(parameters)]))
	}
	// Nothing of its own but phantom members: the same signatures and index entries as its base,
	// and every property the base lacks is one phantomBrandMember admits.
	for _, kind := range []checker.SignatureKind{checker.SignatureKindCall, checker.SignatureKindConstruct} {
		if len(
			lowering.checker.GetSignaturesOfType(target, kind),
		) != len(lowering.checker.GetSignaturesOfType(base, kind)) {
			return nil, nil
		}
	}
	if len(lowering.checker.GetIndexInfosOfType(target)) != len(lowering.checker.GetIndexInfosOfType(base)) {
		return nil, nil
	}
	// Judged from what the interface itself declares, never from its members' types: a member that
	// redeclares one of the base's (`v: number` over `v: number | string`) would otherwise pass as the
	// base's own and mint a narrowing no check holds (Language's must on #b5w3ycg, Nov 5). So every
	// member the interface declares is a property signature phantomBrandMember admits that the base
	// doesn't have, and nothing else: no method, signature, index entry or redeclaration.
	symbol := declared.Symbol()
	if symbol == nil {
		return nil, nil
	}
	var members []string
	for _, declaration := range symbol.Declarations {
		if declaration.Kind != ast.KindInterfaceDeclaration {
			return nil, nil
		}
		for _, member := range declaration.AsInterfaceDeclaration().Members.Nodes {
			if member.Kind != ast.KindPropertySignature || member.Name() == nil {
				return nil, nil
			}
			property := lowering.checker.GetSymbolAtLocation(member.Name())
			if property == nil ||
				!lowering.phantomBrandMember(property) ||
				lowering.checker.GetPropertyOfType(base, property.Name) != nil {
				return nil, nil
			}
			members = append(members, property.Name)
		}
	}
	if len(members) == 0 {
		return nil, nil
	}
	// Every property the target has is the base's or one of those, so nothing reaches it another way.
	for _, member := range lowering.checker.GetPropertiesOfType(target) {
		if lowering.checker.GetPropertyOfType(base, member.Name) == nil && !slices.Contains(members, member.Name) {
			return nil, nil
		}
	}
	return base, members
}

// mintOperand is what a cast mints from: its operand, or, when the operand is itself a cast to unknown
// (`x as unknown as SortedArray<T>`, the spelling tsc accepts for a required undefined brand member),
// that cast's operand. The hop to unknown is part of the mint and never lowered (brandMintValue lowers
// the operand), so no unknown value is ever made; the hop on its own is an upcast castProof admits as
// on main. Any other hop (`as any`) is judged as its own cast.
func (lowering *lowering) mintOperand(as *ast.AsExpression) (*ast.Node, *checker.Type) {
	operand := ast.SkipParentheses(as.Expression)
	if operand.Kind == ast.KindAsExpression &&
		lowering.checker.GetTypeAtLocation(operand).Flags()&checker.TypeFlagsUnknown != 0 {
		inner := operand.AsAsExpression().Expression
		return inner, lowering.concrete(lowering.checker.GetTypeAtLocation(inner))
	}
	return as.Expression, lowering.concrete(lowering.checker.GetTypeAtLocation(as.Expression))
}

// brandMintValue lowers a mint as the value it mints from, under any `as unknown` hop, which makes no
// value of its own. A literal made right there ([], [a, b]) is made as the brand's base, the slot it's
// written into, so its elements are stored as the base's are. Any other value must already be stored
// as the branded type reads it, or the mint is NotYet: a number[] read as (number | string)[] would read
// its elements by the wrong representation.
func (lowering *lowering) brandMintValue(node *ast.Node, as *ast.AsExpression, mint *brandMint) (ir.Expression, error) {
	operand, from := lowering.mintOperand(as)
	target := lowering.concrete(lowering.checker.GetTypeAtLocation(node))
	literal := ast.SkipParentheses(operand)
	if literal.Kind == ast.KindArrayLiteralExpression || literal.Kind == ast.KindObjectLiteralExpression {
		lowering.keepSlot(literal, mint.base)
	} else if !lowering.sameKeeping(from, target, map[[2]*checker.Type]bool{}) {
		return nil, lowering.notYet(
			node,
			"a brand mint that changes the runtime representation of "+lowering.checker.TypeToString(from),
		)
	}
	lowering.recordBrandMint(node, target, mint)
	return lowering.expression(operand)
}

// brandMintRefusal is a mint written in .a, which .a doesn't admit yet.
func (lowering *lowering) brandMintRefusal(node *ast.Node, target *checker.Type, mint *brandMint) error {
	if !strings.HasSuffix(lowering.program.FileName(ast.GetSourceFileOfNode(node)), ".a") {
		return nil
	}
	return &Refused{
		Where: lowering.program.Where(node),
		What: "a brand mint in .a: a cast to " +
			lowering.checker.TypeToString(target) +
			" that adds only its phantom member " +
			strings.Join(mint.members, ", "),
		Fix: "mint the brand in a .ts file, where the cast is erased and listed in the checked report (rulings.md:29)",
	}
}

// recordBrandMint lists a lowered mint once per site and target, for the checked report.
func (lowering *lowering) recordBrandMint(node *ast.Node, target *checker.Type, mint *brandMint) {
	lowering.listBrandMint(ir.BrandMint{
		Where:   lowering.program.Where(node),
		Target:  lowering.checker.TypeToString(target),
		Members: mint.members,
	})
}

// recordOverloadMint lists an overload mint (overloadPhantomResult) once, at the overload whose promised
// result makes it and named by censusOverload's label, so the report tells it from a cast's (#z1qkw7d).
func (lowering *lowering) recordOverloadMint(
	overload *ast.Node,
	label string,
	promised *checker.Type,
	mint *brandMint,
) {
	lowering.listBrandMint(ir.BrandMint{
		Where:    lowering.program.Where(overload),
		Target:   lowering.checker.TypeToString(promised),
		Members:  mint.members,
		Overload: label,
	})
}

// listBrandMint adds record to the checked report unless the report already holds it.
func (lowering *lowering) listBrandMint(record ir.BrandMint) {
	for _, existing := range lowering.result.BrandMints {
		if existing.Where == record.Where && existing.Target == record.Target && existing.Overload == record.Overload {
			return
		}
	}
	lowering.result.BrandMints = append(lowering.result.BrandMints, record)
}

// castRepair is the fix a refused cast names, by file kind. In .a a cast to a union member is refused too
// (keptCheckDowncastRefusal), so .a narrows by the tag; .ts keeps the checked member cast.
func (lowering *lowering) castRepair(node *ast.Node) string {
	if strings.HasSuffix(lowering.program.FileName(ast.GetSourceFileOfNode(node)), ".a") {
		return "use a proven upcast, narrow a discriminated union by its tag (`if (shape.kind !== 'Circle') panic('why')`), downcast along nominal class ancestry, or move the file to `.ts`, where a member cast is checked (adamic/no-unchecked-cast)"
	}
	return "use a proven upcast, cast a discriminated object union with unique literal or enum tags to members or a sub-union, or downcast along nominal class ancestry (adamic/no-unchecked-cast)"
}

func (lowering *lowering) castAssignable(source, target *checker.Type) bool {
	return lowering.castAssignableAt(nil, source, target)
}

// castAssignableAt is castAssignable for the value at operand: its widening is judged as at any slot,
// so a fresh literal ([]) held by nothing else relates by its own elements (freshOrWidened). A nil
// operand is a type with no value behind it, judged by widened alone. One list of rules for both, so a
// rule added to one can't miss the other (Lower's should on #yth65gz).
func (lowering *lowering) castAssignableAt(operand *ast.Node, source, target *checker.Type) bool {
	if !lowering.classAssignable(source, target) || !lowering.enumAssignable(source, target) {
		return false
	}
	if operand != nil {
		if lowering.freshOrWidened(operand, source, target) != nil {
			return false
		}
	} else if lowering.widened(source, target, map[[2]*checker.Type]bool{}) != nil {
		return false
	}
	// Two walks guard an optional field a view hides. A value at a cast (an operand) is judged by
	// optionalRelationFailure with the operand as its origin, which follows containers and judges an
	// object literal written there exactly: a missing optional field is absent, unless it spreads. The
	// castOptionalFields walk, over every member, misjudges such a value (measured on Golem and Cloud,
	// #yth65gz): it refused a T[] seen as ReadonlyArray<T> by the array's lib members, and a { a: 1 }
	// missing an optional b. So it's skipped for an array seen as an array and for an object literal,
	// where optionalRelationFailure is the judge. A type with no value (castAssignable) keeps both.
	if !(operand != nil && (lowering.arrayLikeType(source) && lowering.arrayLikeType(target) ||
		ast.SkipParentheses(operand).Kind == ast.KindObjectLiteralExpression)) {
		if !lowering.castOptionalFields(source, target, map[[2]*checker.Type]bool{}) {
			return false
		}
	}
	return lowering.optionalRelationFailure(source, target, operand, map[[2]*checker.Type]bool{}) == ""
}

// arrayLikeType is whether a type is an array, mutable or readonly, by the checker's own test. A cast is
// judged on the brand, so a phantom extension isn't one here, though lowering holds it as its base
// (unbranded.go): this asks the checker directly, and keeps isLibraryType's unbranding off the brand.
func (lowering *lowering) arrayLikeType(proven *checker.Type) bool {
	if base, _ := lowering.phantomExtension(proven); base != nil {
		return false
	}
	return lowering.checker.IsArrayType(proven) || lowering.isLibraryType(proven, "ReadonlyArray")
}

// A structural view can hide an optional field of an incompatible type. Assignability permits
// adding that field back, but a cast cannot prove what the hidden field holds. Follow nested
// readonly views and callable results too; nominal class construction already proves its fields.
// Mutates: seen holds the pairs on the walk's path, each marked going in and deleted coming out, so the caller's
// set comes back as it went in.
func (lowering *lowering) castOptionalFields(source, target *checker.Type, seen map[[2]*checker.Type]bool) bool {
	pair := [2]*checker.Type{source, target}
	if source == target || seen[pair] || isClassInstance(target) {
		return true
	}
	seen[pair] = true
	defer delete(seen, pair)
	if source.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range source.Types() {
			if !lowering.castOptionalFields(member, target, seen) {
				return false
			}
		}
		return true
	}
	if target.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range target.Types() {
			if lowering.checker.IsTypeAssignableTo(source, member) &&
				lowering.castOptionalFields(source, member, seen) {
				return true
			}
		}
		return false
	}
	if !lowering.structured(source) || !lowering.structured(target) {
		return true
	}
	from, to := lowering.checker.GetSignaturesOfType(
		source,
		checker.SignatureKindCall,
	), lowering.checker.GetSignaturesOfType(target, checker.SignatureKindCall)
	if len(from) == 1 && len(to) == 1 {
		if !lowering.castOptionalFields(
			lowering.checker.GetReturnTypeOfSignature(from[0]),
			lowering.checker.GetReturnTypeOfSignature(to[0]),
			seen,
		) {
			return false
		}
		for index, parameter := range to[0].Parameters() {
			if index < len(from[0].Parameters()) && !lowering.castOptionalFields(
				lowering.checker.GetTypeOfSymbol(parameter),
				lowering.checker.GetTypeOfSymbol(from[0].Parameters()[index]),
				seen,
			) {
				return false
			}
		}
		return true
	}
	if source.Flags()&checker.TypeFlagsObject != 0 &&
		target.Flags()&checker.TypeFlagsObject != 0 &&
		source.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
		target.ObjectFlags()&checker.ObjectFlagsReference != 0 {
		fromArguments, toArguments := lowering.checker.GetTypeArguments(
			source,
		), lowering.checker.GetTypeArguments(target)
		for index, argument := range toArguments {
			if index < len(fromArguments) && !lowering.castOptionalFields(fromArguments[index], argument, seen) {
				return false
			}
		}
	}
	for _, property := range lowering.checker.GetPropertiesOfType(target) {
		inside := lowering.checker.GetPropertyOfType(source, property.Name)
		if inside == nil {
			if property.Flags&ast.SymbolFlagsOptional != 0 {
				return false
			}
			continue
		}
		if !lowering.castOptionalFields(
			lowering.checker.GetTypeOfSymbol(inside),
			lowering.checker.GetTypeOfSymbol(property),
			seen,
		) {
			return false
		}
	}
	return true
}

// unbrandedCastSource is the source a cast's road is judged on (Compiler's ruling on #eg3krrp, engine 1's first
// shape on #db79g62): each member not assignable to target that phantomExtension names as a phantom over a base held
// at the member's own representation reads as that base, down its brand chain (tsc's LeftHandSideExpression to
// UpdateExpression to ... to Node). A phantom brand holds no field at run time, so a value held as Expression is the
// Node it extends, and a cast from that Node is checked at least as hard: unbranding only widens what the road may
// assume. A member assignable to target keeps its brand, so a cast that only removes undefined or null stays
// presentCast's (`Expression | undefined` as Expression). A brand over a base held otherwise stays, since reading it as
// its base would change which road reads the storage. The road sees this source; the target, the cast's stop words,
// castValue's message and every rule after the cast see the types as written. interfaceCast, handed the road's
// source, words its own run-time failure and its vacuous-tag refusal from it, so those name the base (#nsmg5k0).
// Its view registers over the base too, so a read of a brand's own name would be checked: none is read. A member
// phantomExtension doesn't name, such as tsc's Declaration, which declares symbol beside its brand, keeps its type.
func (lowering *lowering) unbrandedCastSource(source, target *checker.Type) *checker.Type {
	members := castMembers(source)
	changed := false
	kept := make([]*checker.Type, 0, len(members))
	for _, member := range members {
		if !lowering.checker.IsTypeAssignableTo(member, target) {
			// A chain is as long as its interfaces; the bound only fails closed, leaving a deeper member branded.
			for depth := 0; depth < 16; depth++ {
				base, _ := lowering.phantomExtension(member)
				if base == nil {
					break
				}
				of, known := lowering.representation(member)
				baseOf, baseKnown := lowering.representation(base)
				if !known || !baseKnown || of != baseOf {
					break
				}
				member = base
				changed = true
			}
		}
		kept = append(kept, member)
	}
	if !changed {
		return source
	}
	if len(kept) == 1 {
		return kept[0]
	}
	return lowering.checker.GetUnionType(kept)
}

// intersectionViewTarget is whether a cast to an intersection takes castRoad's structural view (engine 1's second
// shape, Adamic's ruling on #db79g62). An intersection of plain objects has one property set, the checker's, so a view
// that checks every read against it is exactly as sound as one object's view. Its premises:
//  1. every member is a plain view object (plainViewObject), so no class, callable, index, array, tuple or phantom
//     brand, and no type parameter, which is no object;
//  2. the view reads the checker's merged properties, never one member's declaration, and so does its optionality
//     (premise 6): a field one member requires is required;
//  3. the view-site rule doesn't refuse the cast's view (viewCastRefusal): tsc's merge makes a field writable when any
//     member is, so a write through the view to a field the source holds readonly is judged as readonly made writable,
//     and such a cast keeps its stop (Language's must). castRefusal's view-site rule (1900) refuses it on its own too,
//     so the must is held twice, and the arm never turns its own cast from NotYet into Refused;
//  5. a merged property the checker types never, where members disagree on a field, can't be held by any value, so the
//     cast is refused at the cast, naming the field.
//
// Premise 4, no new run-time mechanism, is the structural view's own: its reads are the plain view's checks. An
// intersection tsc reduces to never, such as two literal tags that can't meet, never takes the arm: tsc lists no
// property of it, so premise 5 couldn't see it and the view would check nothing, a cast to never no value can hold
// (#4a97jgf, measured: main stops it at the cast, and the arm without this test let it past castProof). It keeps main's
// stop. The reduction, premise 1 and premise 5's field are viewableIntersection's, which kindUnionCast asks of a
// union member too.
func (lowering *lowering) intersectionViewTarget(node *ast.Node, target *checker.Type) (bool, error) {
	ok, neverField := lowering.viewableIntersection(target)
	if !ok {
		return false, nil
	}
	if neverField != nil {
		return false, &Refused{Where: lowering.program.Where(node), What: "a cast to " +
			lowering.checker.TypeToString(target) +
			", whose field " +
			neverField.Name +
			" its members type so differently that no value holds it", Fix: lowering.castRepair(node)}
	}
	return lowering.viewCastRefusal(node) == nil, nil
}

// viewableIntersection is whether intersection is one a checked view reads as one object, by the checker's merged
// properties, and the first of those properties the checker types never (#sm4tzrn): one judgment shared by a cast to
// the intersection (intersectionViewTarget) and a kind union holding it as a member (kindUnionCast), so the two roads
// can't drift on what an intersection of plain objects is. It asks more than view_lazy.go's plainObjectIntersection,
// the view family test l.view makes of every intersection: that one asks what a view can describe, this one whether a
// cast may be believed through it. ok is false for an intersection tsc reduces to never, asked first, since tsc lists
// no property of it and the field test below would pass it with nothing to check; and for one with a member that isn't
// a plain view object (plainViewObject), a type parameter among them. neverField is asked only where ok holds, and nil
// where every merged property holds some value: a field the members type apart holds none, and each caller says what
// that means for its own cast.
func (lowering *lowering) viewableIntersection(intersection *checker.Type) (ok bool, neverField *ast.Symbol) {
	if enumTagReducedType(lowering.checker, intersection).Flags()&checker.TypeFlagsNever != 0 {
		return false, nil
	}
	for _, member := range intersection.Types() {
		if !lowering.plainViewObject(member) {
			return false, nil
		}
	}
	for _, property := range lowering.checker.GetPropertiesOfType(intersection) {
		if lowering.checker.GetTypeOfSymbol(property).Flags()&checker.TypeFlagsNever != 0 {
			return true, property
		}
	}
	return true, nil
}

// castRefusal refuses a cast the runtime can't check, and records a checked one in
// l.refusal.checkedCasts, and an overlap or structural view in l.refusal.viewCasts, for
// stringWideningRefusal (3100).
func (lowering *lowering) castRefusal(node *ast.Node) error {
	// An allocator getter's cast to any is admitted only as a road to a new's callee, which only the lowered
	// program shows: its refusal is kept, and given back where checkFunctionConstructorRoads finds the road
	// doesn't close (#837zjkt, function_constructor.go).
	if node.Kind == ast.KindAsExpression && lowering.allocatorGetterCast(node) != nil {
		stop := lowering.erasedWritableViewCast(node)
		if stop == nil {
			_, stop = lowering.castProofAt(node, true)
		}
		if stop != nil {
			lowering.deferAnyRoad(node, stop, true)
		}
		return nil
	}
	if node.Kind == ast.KindAsExpression && lowering.processPath(node.AsAsExpression().Expression) == "" {
		if erasedWritableViewCastError := lowering.erasedWritableViewCast(node); erasedWritableViewCastError != nil {
			return erasedWritableViewCastError
		}
		proof, castProofAtError := lowering.castProofAt(node, true)
		if castProofAtError != nil {
			return castProofAtError
		}
		// Every road checksRoad lists (cast.go), and the array arm castValue takes before castRoadValue, lands in one
		// of the two maps below: a check the runtime makes (checkedCasts) or a view (viewCasts). A road added to
		// checksRoad joins one of them here too, or the unchecked-widening rule never judges it (Lower's should on
		// #eg3krrp).
		if proof.interfaceView ||
			len(proof.allowed) > 0 ||
			len(proof.classes) > 0 ||
			proof.kindUnion != nil ||
			proof.arrayArm != nil {
			if lowering.refusal.checkedCasts == nil {
				lowering.refusal.checkedCasts = map[*ast.Node]bool{}
			}
			lowering.refusal.checkedCasts[node] = true
		}
		// An untagged union's cast is a view cast too: its write judgment walks past its tag, which its own test
		// checks at the cast (untaggedWidening), so the unchecked-widening rule judges it past the slots its view
		// checks (viewCastRefusal), never as a plain widening that would refuse the open kind it tests (#qxt10dd).
		if proof.overlap || proof.structuralView || proof.untagged {
			if lowering.refusal.viewCasts == nil {
				lowering.refusal.viewCasts = map[*ast.Node]bool{}
			}
			lowering.refusal.viewCasts[node] = true
		}
	}
	return nil
}

func (lowering *lowering) castProof(node *ast.Node) (castProof, error) {
	return lowering.castProofAt(node, false)
}

func (lowering *lowering) castProofAt(node *ast.Node, beforeRelationViews bool) (castProof, error) {
	as := node.AsAsExpression()
	if as.Type.Kind == ast.KindTypeReference &&
		ast.IsIdentifier(as.Type.AsTypeReferenceNode().TypeName) &&
		as.Type.AsTypeReferenceNode().TypeName.Text() == "const" {
		return castProof{}, nil
	}
	source := lowering.concrete(lowering.checker.GetTypeAtLocation(as.Expression))
	target := lowering.concrete(lowering.checker.GetTypeAtLocation(node))
	if lowering.phantomCast(source, target) {
		return castProof{}, nil
	}
	// A value the host audit models as never is never had, so its cast has nothing to check, whatever
	// the operand's declared any says (host-any.md's Modelled rows).
	if lowering.hostModelledNever(as.Expression) {
		return castProof{}, nil
	}
	operand, from := lowering.mintOperand(as)
	if mint := lowering.brandMintOf(operand, from, target); mint != nil {
		return castProof{brandMint: mint}, lowering.brandMintRefusal(node, target, mint)
	}
	// The road is judged on the source with its phantom members unbranded (unbrandedCastSource), while every exit
	// that finds none names its branch, and castStop words it (lowering_cast_stop.go), from the source and target as
	// written, undefined included, so an absent arm's cast reads as the program spelled it.
	written := source
	source = lowering.unbrandedCastSource(source, target)
	stop := func(cause castCause, field string) error {
		return lowering.castStop(node, cause, written, target, field)
	}
	inner := ast.SkipParentheses(as.Expression)
	if inner.Kind == ast.KindAsExpression &&
		lowering.checker.GetTypeAtLocation(inner).Flags()&checker.TypeFlagsUnknown != 0 {
		if lowering.overloadDefaultPair(node) {
			return castProof{overloadDefault: true}, nil
		}
		// The pair's words name the innermost value, which is what the program has.
		return castProof{}, lowering.castStop(
			node,
			castDouble,
			lowering.concrete(lowering.checker.GetTypeAtLocation(inner.AsAsExpression().Expression)),
			target,
			"",
		)
	}
	if source.Flags()&checker.TypeFlagsAny != 0 || target.Flags()&checker.TypeFlagsAny != 0 {
		return castProof{}, stop(castAny, "")
	}
	if lowering.captureFreeSplit(as.Expression, target) {
		return castProof{}, nil
	}
	if lowering.speculativeCast(node) {
		return castProof{speculation: true}, nil
	}
	if lowering.nodeArrayCast(node) {
		return castProof{nodeArray: true}, nil
	}
	if lowering.constructionCast(node) {
		return castProof{construction: true}, nil
	}
	members, targets := castMembers(source), castMembers(target)
	allClasses := true
	for _, member := range append(append([]*checker.Type{}, members...), targets...) {
		allClasses = allClasses && isClassInstance(member)
	}
	var upcastFailure error
	// A structural assignability result is only an upcast candidate. Nominal
	// downcasts may also look assignable, but still need their runtime identity check.
	if lowering.checker.IsTypeAssignableTo(source, target) ||
		lowering.checker.IsTypeAssignableTo(lowering.checker.GetWidenedType(source), target) {
		provenRelationError := lowering.provenRelation(node, as.Expression, lowering.checker.GetTypeAtLocation(node))
		if provenRelationError == nil {
			return castProof{}, nil
		}
		rawSource, rawTarget := lowering.checker.GetTypeAtLocation(
			as.Expression,
		), lowering.checker.GetTypeAtLocation(node)
		optionalFallthrough := !allClasses &&
			lowering.checkedAssertionSource(node) &&
			lowering.optionalOnlyRelationFailure(as.Expression, rawTarget)
		if optionalFallthrough {
			// The ordinal 1900 walk defers this relation to rule 3300. Lowering needs its recorded view.
			if beforeRelationViews {
				return castProof{}, nil
			}
			if requireOptionalCastViewError := lowering.requireOptionalCastView(
				node,
				as.Expression,
				rawSource,
				rawTarget,
				target,
			); requireOptionalCastViewError != nil {
				return castProof{}, requireOptionalCastViewError
			}
		} else {
			if reason, ok := provenRelationError.(*Refused); ok {
				reason.Fix += "; " + lowering.castRepair(node)
			}
			if !allClasses ||
				lowering.optionalRelationFailure(
					rawSource,
					rawTarget,
					as.Expression,
					map[[2]*checker.Type]bool{},
				) != "" ||
				lowering.freshOrWidened(as.Expression, rawSource, rawTarget) != nil {
				return castProof{}, provenRelationError
			}
			upcastFailure = provenRelationError
		}
	}

	if !allClasses && lowering.checker.IsTypeAssignableTo(source, target) {
		if refuseWideningError := lowering.refuseWidening(node); refuseWideningError != nil {
			if reason, ok := refuseWideningError.(*Refused); ok {
				reason.Fix += "; " + lowering.castRepair(node)
			}
			return castProof{}, refuseWideningError
		}
	}
	if allClasses {
		for _, wanted := range targets {
			related := false
			for _, member := range members {
				if lowering.castAssignable(wanted, member) &&
					lowering.nominalAncestor(wanted, member, map[[2]*checker.Type]bool{}) {
					if !lowering.classCastArguments(member, wanted) {
						return castProof{}, stop(castClassArguments, "")
					}
					related = true
				}
				// An erased identity cannot distinguish incompatible arguments of the same
				// generic class, even if another source member provides a valid ancestor.
				if lowering.classView(member, lowering.classNodeFor(wanted)) != nil &&
					!lowering.nominalAncestor(member, wanted, map[[2]*checker.Type]bool{}) {
					return castProof{}, stop(castClassArguments, "")
				}
			}
			if !related {
				if upcastFailure != nil {
					return castProof{}, upcastFailure
				}
				return castProof{}, stop(castClassAncestry, "")
			}
		}
		return castProof{classes: targets}, nil
	}
	// Where the stop below would be castArrayArm, Array.isArray at the cast may decide it.
	if arm := lowering.arrayArmCast(source, target); arm != nil {
		return castProof{arrayArm: arm}, nil
	}
	// object with undefined beside it, cast to a dictionary of unknown values that keeps undefined, is the checked
	// dictionary view, taken where unionCastCause would answer castIndexSignature: absentArm wants two members beside
	// undefined, or one beside a target that is a plain object, which a dictionary isn't. dictionaryView's own tests
	// come first, since they turn away nearly every cast before the cause is asked.
	if source.Flags()&checker.TypeFlagsUnion != 0 &&
		lowering.dictionaryView(node, source, target) &&
		lowering.unionCastCause(members, target) == castIndexSignature {
		return castProof{dictionaryView: true}, nil
	}
	if present := lowering.absentArm(source, target); present != nil {
		if present.Flags()&checker.TypeFlagsUnion != 0 {
			proof, unionMemberProofError := lowering.unionMemberProof(node, present, target, stop)
			proof.absent = unionMemberProofError == nil
			return proof, unionMemberProofError
		}
		// One object beside undefined takes castRoad's road for that object alone (`node as SourceFile` of a
		// `Node | undefined`, cause K of #eg3krrp), and only where that road is the interface downcast its tag
		// proves. Any other road, or a stop on that one, leaves the cast to the stop it had, so a view's own refusal
		// never replaces a NotYet. Only in .ts: .a refuses the checked downcast (keptCheckDowncastRefusal), and the
		// narrowing it would offer an interface view doesn't read the tag through ?., so .a keeps main's refusal.
		if lowering.checkedAssertionSource(node) {
			if proof, castRoadError := lowering.castRoad(
				node,
				present,
				target,
				stop,
			); castRoadError == nil && proof.interfaceView {
				proof.absent = true
				return proof, nil
			}
		}
	}
	if lowering.presentCast(node, source, target) {
		return castProof{present: true}, nil
	}
	// The inner road is found from the present types, but stop words it on the cast as written, so a pair with
	// no road names its own cause (an untagged union, a sideways view) rather than the undefined it keeps,
	// which is no longer what stops it. interfaceCast and kindUnionCast word a vacuous tag from the types
	// they're given, so that refusal, and interfaceCast's failure at run time, name the present types.
	if lowering.keepsNullishCast(node, source, target) {
		proof, castRoadError := lowering.castRoad(
			node,
			lowering.checker.GetNonNullableType(source),
			lowering.checker.GetNonNullableType(target),
			stop,
		)
		proof.keepsNullish = castRoadError == nil
		return proof, castRoadError
	}
	return lowering.castRoad(node, source, target, stop)
}

// castRoad is the road castProof finds once the cast's operand has had its say: one object's tag, a kind
// union, a structural view, or a union's tag over its members. It reads only the types it's given and node
// for the cast's file and place, never node's operand, so a composed cast can run it from types that aren't
// the operand's own (a cast that keeps nullish, run on its present members, #b5w3ycg). stop words a branch
// that finds no road, as unionMemberProof's does, with the cast's own source and target.
func (lowering *lowering) castRoad(
	node *ast.Node,
	source, target *checker.Type,
	stop func(castCause, string) error,
) (castProof, error) {
	if source.Flags()&checker.TypeFlagsUnion == 0 {

		// A proof's view is no view: neither its origin nor its contract's getters outlive it.
		origins, getters := len(lowering.result.ViewOrigins), len(lowering.contractGetters)
		defer func() {
			lowering.result.ViewOrigins = lowering.result.ViewOrigins[:origins]
			lowering.contractGetters = lowering.contractGetters[:getters]
		}()
		if checked, interfaceCastError := lowering.interfaceCast(
			node,
			ir.Read{Of: ir.Object},
			source,
			target,
		); checked != nil || interfaceCastError != nil {
			proof := castProof{interfaceView: checked != nil}
			// The tag the view tests, which .a's refusal names in the narrowing it offers.
			if cast, isCast := checked.(ir.CheckedCast); isCast {
				proof.field = cast.Field
			}
			return proof, interfaceCastError
		}
		if cast, kindUnionCastError := lowering.kindUnionCast(
			node,
			source,
			target,
		); cast != nil || kindUnionCastError != nil {
			return castProof{kindUnion: cast}, kindUnionCastError
		}
		from, fromKnown := lowering.representation(source)
		to, toKnown := lowering.representation(target)
		// An intersection of plain objects is one object's view of the checker's merged properties (engine 1's second
		// shape, Adamic's ruling on #db79g62, amending rulings.md's descriptor row): intersectionViewTarget's premises.
		viewTarget := target.Flags()&checker.TypeFlagsObject != 0
		if !viewTarget && target.Flags()&checker.TypeFlagsIntersection != 0 {
			ok, intersectionViewTargetError := lowering.intersectionViewTarget(node, target)
			if intersectionViewTargetError != nil {
				return castProof{}, intersectionViewTargetError
			}
			viewTarget = ok
		}
		if source.Flags()&checker.TypeFlagsObject != 0 &&
			viewTarget &&
			fromKnown &&
			toKnown &&
			from == ir.Object &&
			to == ir.Object &&
			!isClassInstance(target) &&
			lowering.checker.IsTypeAssignableTo(target, source) &&
			lowering.widened(target, source, map[[2]*checker.Type]bool{}) == nil &&
			len(lowering.checker.GetIndexInfosOfType(target)) == 0 {
			return castProof{structuralView: true}, nil
		}

		cause, detail := lowering.objectCastCause(source, target), ""
		if cause == castIndexSignature && lowering.dictionaryView(node, source, target) {
			return castProof{dictionaryView: true}, nil
		}
		switch cause {
		case castUnionTarget, castWidenedMember, castIntersectionMember:
			cause, detail = lowering.unionTargetCause(source, lowering.checker.GetNonNullableType(target))
			// One plain object cast to a union target no literal tag tells apart (`type as ObjectFlagsType` of a
			// Type, cause U of #eg3krrp) is union target (a)'s view, the source taken as the union's one member
			// (Compiler's ruling, rulings.md:18). Only where unionTargetCause found no intersection member and no
			// member widening a field the source writes, and only where the arm's own tests pass; otherwise the
			// cast keeps the stop it had.
			if cause == castUnionTarget &&
				lowering.untaggedUnionArm(node, source, target, []*checker.Type{source}, castMembers(target)) {
				return castProof{untagged: true}, nil
			}
		case castWidenedTarget:
			detail = lowering.widenedWords(lowering.checker.GetNonNullableType(target), source)
		case castFieldRefinement:
			detail = lowering.refinedField(source, lowering.checker.GetNonNullableType(target))
		}
		return castProof{}, stop(cause, detail)
	}
	if _, objectWrite := lowering.unionMemberWriteGate(source); objectWrite {
		if cast, kindUnionCastError := lowering.kindUnionCast(
			node,
			source,
			target,
		); cast != nil || kindUnionCastError != nil {
			return castProof{kindUnion: cast}, kindUnionCastError
		}
	}
	return lowering.unionMemberProof(node, source, target, stop)
}

// absentArm is source without its undefined, where the cast is a member cast over a represented union
// with undefined beside it (`node as IsContainer` of a `HasContainerFlags | undefined`), or a downcast of the
// one object beside it (`node as SourceFile` of a `Node | undefined`): the source holds one plain undefined
// and other members, none of them void, null or a phantom undefined, and the target holds no undefined, void
// or null. Two or more other members are the union unionMemberProof proves. One is a plain object a checked
// view reads (plainViewObject), cast to another, and not assignable to it, so the cast claims more than
// presence: a cast that only removes undefined is presentCast's road, which makes one presence check and
// nothing after it. Otherwise nil, and the cast is judged as it was. A target that keeps undefined passes an
// absent value through, which is keepsNullishCast's road.
func (lowering *lowering) absentArm(source, target *checker.Type) *checker.Type {
	if source.Flags()&checker.TypeFlagsUnion == 0 ||
		lowering.includesUndefined(target) ||
		lowering.includesNull(target) {
		return nil
	}
	undefined, others := 0, 0
	for _, member := range source.Types() {
		switch {
		case member.Flags() == checker.TypeFlagsUndefined:
			undefined++
		case member.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsVoid|checker.TypeFlagsNull) != 0 ||
			lowering.phantomUndefined(member):
			return nil
		default:
			others++
		}
	}
	if undefined != 1 || others == 0 {
		return nil
	}
	present := lowering.checker.GetNonNullableType(source)
	if others == 1 {
		if !lowering.plainViewObject(present) ||
			!lowering.plainViewObject(target) ||
			lowering.checker.IsTypeAssignableTo(present, target) {
			return nil
		}
		return present
	}
	if present.Flags()&checker.TypeFlagsUnion == 0 || len(present.Types()) != others {
		return nil
	}
	return present
}

// presentCast is whether a cast in .ts claims presence and nothing else: its source holds plain undefined, plain
// null or both beside its other members, its target is by the checker's identity the source's non-nullable
// type, and castStop would word it as removing them (castDropsNullish), so it is no primitive, array,
// intersection or dictionary the ledger rules apart (`args[0] as Expression` of an `Expression | undefined`, tsc's
// four sites, #b5w3ycg). Such a cast is `args[0]!` spelled as a cast, so it lowers as the check `!` makes
// (nonNullValue). A target keeping either one, a void or a phantom undefined, and any cast in .a, where `!` is
// refused too (checkedAssertionSource), stay as castProof judges them.
func (lowering *lowering) presentCast(node *ast.Node, source, target *checker.Type) bool {
	if !lowering.checkedAssertionSource(node) || source.Flags()&checker.TypeFlagsUnion == 0 {
		return false
	}
	nullish := false
	for _, member := range source.Types() {
		switch {
		case member.Flags() == checker.TypeFlagsUndefined || member.Flags() == checker.TypeFlagsNull:
			nullish = true
		case member.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsVoid|checker.TypeFlagsNull) != 0 ||
			lowering.phantomUndefined(member):
			return false
		}
	}
	return nullish &&
		checker.Checker_isTypeIdenticalTo(lowering.checker, lowering.checker.GetNonNullableType(source), target) &&
		lowering.unionCastCause(source.Types(), target) == castDropsNullish
}

// keepsNullishCast is whether a cast in .ts keeps what its source holds of undefined and null and claims
// something of the rest (`x as L | undefined` of an `N | undefined`, #b5w3ycg), so its meaning composes: a
// nullish value passes through as itself, and a present one is the cast from the present source to the
// present target, which castRoad may already have a road for. Both sides hold only plain undefined or null
// beside other members, as presentCast asks, and the target keeps one. A source with none qualifies
// (binder.ts:2467's `Node as IsBlockScopedContainer | undefined`). Every nullish member the source holds must
// be in the target: an Object holds null and undefined as one null pointer, so a source's null cast to a
// target that keeps only undefined, or the reverse, would print as the target says where Node prints the
// other, and keeps castKeepsNullish's stop. So does a present pair of classes, whose road is castProof's class
// branch, which castRoad doesn't reach, and any cast in .a, where a checked downcast is refused.
func (lowering *lowering) keepsNullishCast(node *ast.Node, source, target *checker.Type) bool {
	if !lowering.checkedAssertionSource(node) {
		return false
	}
	sourceUndefined, sourceNull, sourcePresent, plain := lowering.plainNullish(source)
	if !plain || len(sourcePresent) == 0 {
		return false
	}
	targetUndefined, targetNull, targetPresent, plain := lowering.plainNullish(target)
	if !plain ||
		len(targetPresent) == 0 ||
		!targetUndefined && !targetNull ||
		sourceUndefined && !targetUndefined ||
		sourceNull && !targetNull {
		return false
	}
	for _, member := range append(append([]*checker.Type{}, sourcePresent...), targetPresent...) {
		if !isClassInstance(member) {
			return true
		}
	}
	return false
}

// plainNullish is whether proven holds plain undefined and plain null, and its other members. plain is false
// where a member is void, a phantom undefined, or carries undefined or null beside other flags, which
// keepsNullishCast leaves as castProof judges it.
func (lowering *lowering) plainNullish(
	proven *checker.Type,
) (undefined, null bool, present []*checker.Type, plain bool) {
	for _, member := range castMembers(proven) {
		switch {
		case member.Flags() == checker.TypeFlagsUndefined:
			undefined = true
		case member.Flags() == checker.TypeFlagsNull:
			null = true
		case member.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsVoid|checker.TypeFlagsNull) != 0 ||
			lowering.phantomUndefined(member):
			return false, false, nil, false
		default:
			present = append(present, member)
		}
	}
	return undefined, null, present, true
}

// overlapTarget is a cast from a represented union to one object type that no member is and some member upcasts
// to by Adamic's relation (`node as NamedDeclaration` of a union whose members are each a declaration or not,
// #b5w3ycg 2d). Its claim is a shape, not a tag: by width a value of any member type can hold the target's fields,
// so a tag test would stop a true claim (Language's must on 49e90c66). Adamic ruled it under rulings.md:18, the
// tag check where the tag decides the claim and the checked view everywhere else, so it's a checked view of the
// target with no test at the cast (overlapViewCast).
func (lowering *lowering) overlapTarget(members, targets []*checker.Type) bool {
	if len(targets) != 1 || targets[0].Flags()&checker.TypeFlagsObject == 0 || isClassInstance(targets[0]) {
		return false
	}
	for _, member := range members {
		if lowering.castAssignable(member, targets[0]) && lowering.castAssignable(targets[0], member) {
			return false
		}
	}
	for _, member := range members {
		if lowering.castAssignable(member, targets[0]) {
			return true
		}
	}
	return false
}

// unionMemberProof proves a cast from a represented union to some of its members by a tag every
// member holds as a distinct literal. stop words the branch that finds no proof (castStop). node is the
// cast, whose target's view contract the untagged arm's write judgment reads (untaggedWidening).
func (lowering *lowering) unionMemberProof(
	node *ast.Node,
	source, target *checker.Type,
	stop func(castCause, string) error,
) (castProof, error) {
	members, targets := castMembers(source), castMembers(target)
	if field, objectWrite := lowering.unionMemberWriteGate(source); field != "" {
		if !objectWrite {
			return castProof{}, stop(lowering.unionCastCause(members, target), "")
		}
		return castProof{}, stop(castUnionWrite, field)
	}
	if lowering.overlapTarget(members, targets) {
		return castProof{overlap: true}, nil
	}
	if lowering.untaggedUnionArm(node, source, target, members, targets) {
		return castProof{untagged: true}, nil
	}
	// Checking kind cannot prove a refinement of a member's payload or callback signature.
	for _, wanted := range targets {
		found := false
		for _, member := range members {
			if lowering.castAssignable(member, wanted) && lowering.castAssignable(wanted, member) {
				found = true
			}
		}
		if !found {
			// A refinement is the ledger's payload refinement: narrower than a member of a union its tag tells
			// apart. Narrower than a member of an untagged union is an untagged downcast (unionCastCause).
			if lowering.distinctTagField(members) {
				for _, member := range members {
					if lowering.castAssignable(wanted, member) {
						return castProof{}, stop(castRefinement, "")
					}
				}
			}
			return castProof{}, stop(lowering.unionCastCause(members, target), "")
		}
	}
	// ambiguous is the first field every member holds a literal in that still tells no member apart, which
	// the ledger refuses (a duplicate, an enum alias, mixed representations), where a union with no such
	// field at all wants the checked view nobody has built (castUntaggedUnion).
	ambiguous := ""
	for _, property := range lowering.checker.GetPropertiesOfType(members[0]) {
		proof := castProof{field: property.Name}
		literals := []*checker.Type{}
		valid := true
		for _, member := range members {
			literal := lowering.fieldLiteral(member, proof.field)
			// A one-member enum's member holds any number, so it tells no member apart (tagHoldsAnyNumber).
			if literal == nil || lowering.tagHoldsAnyNumber(literal) {
				valid = false
				if literal == nil {
					literals = nil
				}
				break
			}
			// Enum aliases compare by runtime value, including aliases from different enums.
			for _, previous := range literals {
				if !tagLiteralsDistinct(previous, literal) {
					valid = false
				}
			}
			literals = append(literals, literal)
			if lowering.castAssignable(member, target) {
				proof.allowed = append(proof.allowed, literal)
			}
		}
		if valid && len(proof.allowed) > 0 {
			return proof, nil
		}
		if ambiguous == "" && !valid && literals != nil {
			ambiguous = proof.field
		}
	}
	if ambiguous != "" {
		return castProof{}, stop(castAmbiguousTag, ambiguous)
	}
	return castProof{}, stop(lowering.unionCastCause(members, target), "")
}

// unionMemberWriteGate reports the writable field that would stop the legacy
// proof and whether the stop is the writable-object-union refusal.
func (lowering *lowering) unionMemberWriteGate(source *checker.Type) (field string, objectWrite bool) {
	field = lowering.castUnionWrites(source)
	if field == "" {
		return "", false
	}
	// Primitive and array methods can look like writable slots. Keep their
	// own cast cause, rather than treating them as object-union writes.
	for _, member := range source.Types() {
		if castPrimitiveMember(member) || lowering.castArrayLike(member) {
			return field, false
		}
	}
	return field, true
}

// Writing through a union view must not change a member's tag or narrow payload promise. A common
// mutable slot is safe only if everything the union can write fits every member that owns it. The answer
// is the first field that doesn't, for the refusal to name, or "" when every one does. A name no member
// declares writable (castUnionUnwritten) is no slot.
func (lowering *lowering) castUnionWrites(source *checker.Type) string {
	for _, property := range lowering.checker.GetPropertiesOfType(source) {
		if lowering.checker.IsReadonlySymbol(property) ||
			property.Flags&ast.SymbolFlagsMethod != 0 ||
			lowering.castUnionUnwritten(source, property.Name) {
			continue
		}
		written := lowering.checker.GetTypeOfSymbol(property)
		for _, member := range source.Types() {
			inside := lowering.checker.GetPropertyOfType(member, property.Name)
			if inside == nil || !lowering.castAssignable(written, lowering.checker.GetTypeOfSymbol(inside)) {
				return property.Name
			}
		}
	}
	return ""
}

// castUnionUnwritten is whether every member of source that declares name declares it as a method or a
// readonly field, judged on each member's own symbol. The checker's property for a union is synthetic and
// carries no method flag, so a method every member declares (BuilderProgram | Program's
// getSyntacticDiagnostics) read as a writable field there and refused a cast the rule admits (#b5w3ycg,
// Diagnostics' count). A member that declares the name as a writable field, or whose own symbol is synthetic
// too (an intersection), keeps the slot judged, failing closed. A union holding a primitive or an array keeps
// its methods judged too, so unionMemberProof routes it to its own cause, as it did (castPrimitiveMember,
// castArrayLike): the arm is for object members alone.
func (lowering *lowering) castUnionUnwritten(source *checker.Type, name string) bool {
	for _, member := range source.Types() {
		if castPrimitiveMember(member) || lowering.castArrayLike(member) {
			return false
		}
	}
	found := false
	for _, member := range source.Types() {
		inside := lowering.checker.GetPropertyOfType(member, name)
		if inside == nil {
			continue
		}
		found = true
		if inside.Flags&ast.SymbolFlagsMethod == 0 && !lowering.checker.IsReadonlySymbol(inside) {
			return false
		}
	}
	return found
}

// An erased identity proves no type arguments. Every target parameter must survive directly in
// the source ancestor's arguments, so that nominal invariance already fixes it. A Box<T> whose
// base is a nongeneric Animal is uncheckable; Box<number> and Box<string> have the same tag there.
func (lowering *lowering) classCastArguments(source, target *checker.Type) bool {
	declaration := lowering.classNodeFor(target)
	if declaration == nil || len(declaration.TypeParameters()) == 0 {
		return true
	}
	view := lowering.classView(lowering.checker.GetTypeAtLocation(declaration.Name()), lowering.classNodeFor(source))
	if view == nil {
		return false
	}
	arguments := lowering.checker.GetTypeArguments(view)
	for _, parameter := range declaration.TypeParameters() {
		proven := lowering.checker.GetTypeAtLocation(parameter.Name())
		found := false
		for _, argument := range arguments {
			if argument == proven {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// Ordinary IR exposes the check to both backends and ownership analyses. The operand is one call
// argument; the helper only rereads its parameter, never the source expression.
func (lowering *lowering) checkedClassCast(
	node *ast.Node,
	value ir.Expression,
	targets []*checker.Type,
	message string,
) (ir.Expression, error) {
	identities := []int{}
	for _, target := range targets {
		declaration := lowering.classNodeFor(target)
		if declaration == nil || declaration.Kind != ast.KindClassDeclaration {
			return nil, &Refused{
				Where: lowering.program.Where(node),
				What:  "a cast without a declared class identity",
				Fix:   lowering.castRepair(node),
			}
		}
		if len(declaration.TypeParameters()) > 0 {
			identities = append(identities, lowering.classIdentity(declaration))
		} else {
			instance, instantiateError := lowering.instantiate(declaration, target, node)
			if instantiateError != nil {
				return nil, instantiateError
			}
			identities = append(identities, instance.class)
		}
	}
	function := len(lowering.result.Functions)
	local := len(lowering.result.Locals)
	lowering.result.Locals = append(
		lowering.result.Locals,
		ir.Local{Name: "cast_value", Type: ir.Object, Function: function},
	)
	read := ir.Read{Local: local, Of: ir.Object}
	var condition ir.Expression
	for _, identity := range identities {
		test := ir.InstanceOf{Value: read, Class: identity}
		if condition == nil {
			condition = test
		} else {
			condition = ir.Binary{Operator: ir.Or, Left: condition, Right: test}
		}
	}
	lowering.result.Functions = append(
		lowering.result.Functions,
		ir.Function{Name: "checked_class_cast", Parameters: []int{local}, Returns: ir.Object, Body: []ir.Statement{
			ir.If{Condition: condition, Then: []ir.Statement{ir.Return{Value: read}}},
			ir.Panic{Message: ir.StringConstant{Index: lowering.constant(message)}},
		}},
	)
	return ir.Call{Function: function, Arguments: []ir.Expression{value}, Returns: ir.Object}, nil
}

func (lowering *lowering) prepareSuper(constructor *ast.Node, initializer int) (uint8, error) {
	instance := lowering.instance
	instance.unreadyThis = map[*ast.Node]bool{}
	instance.superStates = map[*ast.Node]uint8{}
	flow := constructorSuperFlow{lowering: lowering, instance: instance}
	for _, parameter := range constructor.Parameters() {
		if readsError := flow.reads(parameter, superUninitialized); readsError != nil {
			return 0, readsError
		}
	}
	state, statementError := flow.statement(constructor.Body(), superUninitialized)
	if statementError != nil {
		return 0, statementError
	}
	instance.superReady = len(lowering.result.Locals)
	lowering.result.Locals = append(
		lowering.result.Locals,
		ir.Local{Name: "superReady", Type: ir.Boolean, Function: initializer},
	)
	lowering.result.Functions[initializer].Body = append(
		lowering.result.Functions[initializer].Body,
		ir.Declare{Local: instance.superReady, Value: ir.BooleanConstant{}},
	)
	return state, nil
}

func (lowering *lowering) superError(message string) ir.Statement {
	return ir.Throw{Value: ir.MakeError{
		Message: ir.StringConstant{Index: lowering.constant(message)},
		Name:    ir.StringConstant{Index: lowering.constant("ReferenceError")},
	}}
}

func (lowering *lowering) superEnd() ir.Statement {
	return ir.If{
		Condition: ir.Unary{Operator: ir.Not, Operand: ir.Read{Local: lowering.instance.superReady, Of: ir.Boolean}},
		Then: []ir.Statement{
			lowering.superError(
				"Must call super constructor in derived class before accessing 'this' or returning from derived constructor",
			),
		},
	}
}

// Conditional super used for effects has the same branch and field-initializer order as if.
func (lowering *lowering) conditionalSuper(node *ast.Node) ([]ir.Statement, bool, error) {
	if lowering.instance == nil || lowering.instance.base == nil || node.Kind != ast.KindConditionalExpression {
		return nil, false, nil
	}
	conditional := node.AsConditionalExpression()
	hasSuper := false
	var visit ast.Visitor
	visit = func(child *ast.Node) bool {
		if ast.IsFunctionLike(child) {
			return false
		}
		if child.Kind == ast.KindCallExpression &&
			ast.SkipParentheses(child.AsCallExpression().Expression).Kind == ast.KindSuperKeyword {
			hasSuper = true
			return true
		}
		return child.ForEachChild(visit)
	}
	visit(node)
	if !hasSuper {
		return nil, false, nil
	}
	condition, conditionError := lowering.condition(conditional.Condition)
	if conditionError != nil {
		return nil, true, conditionError
	}
	yes, expressionStatementError := lowering.expressionStatement(conditional.WhenTrue)
	if expressionStatementError != nil {
		return nil, true, expressionStatementError
	}
	no, expressionStatementError := lowering.expressionStatement(conditional.WhenFalse)
	if expressionStatementError != nil {
		return nil, true, expressionStatementError
	}
	return []ir.Statement{ir.If{Condition: condition, Then: yes, Else: no}}, true, nil
}

// findCyclesFromStart makes, in a first-link lowering, each run of findCycles after the first start from the
// state the first did: the first takes it, every later one puts it back and drops the allocation site ids the
// earlier runs numbered into the IR. A local the first run's tail added, an argument count, has no mark, as
// lowering makes it. Any other lowering runs findCycles once and has nothing put back, so it lowers as before.
func (lowering *lowering) findCyclesFromStart() {
	if !lowering.firstLinkTraps {
		return
	}
	program := lowering.result
	start := lowering.findCyclesStart
	if start == nil {
		start = &findCyclesStart{
			graphTypes:     maps.Clone(program.GraphTypes),
			programTypes:   maps.Clone(program.ProgramTypes),
			restGraphTypes: maps.Clone(program.RestGraphTypes),
			programPlan:    lowering.programPlan,
			sitings:        lowering.resultSitings,
		}
		for _, local := range program.Locals {
			start.graphCells = append(start.graphCells, local.GraphCell)
			start.programCells = append(start.programCells, local.ProgramRegion)
		}
		for _, function := range program.Functions {
			start.graphClosures = append(start.graphClosures, function.GraphClosure)
			start.programFunctions = append(start.programFunctions, function.ProgramRegion)
		}
		for _, class := range program.Classes {
			start.graphClasses = append(start.graphClasses, class.Graph)
			start.programClasses = append(start.programClasses, class.ProgramRegion)
		}
		lowering.findCyclesStart = start
		return
	}
	program.GraphTypes = maps.Clone(start.graphTypes)
	program.ProgramTypes = maps.Clone(start.programTypes)
	program.RestGraphTypes = maps.Clone(start.restGraphTypes)
	lowering.programPlan = start.programPlan
	for index := range program.Locals {
		program.Locals[index].GraphCell = index < len(start.graphCells) && start.graphCells[index]
		program.Locals[index].ProgramRegion = index < len(start.programCells) && start.programCells[index]
	}
	for index := range program.Functions {
		program.Functions[index].GraphClosure = index < len(start.graphClosures) && start.graphClosures[index]
		program.Functions[index].ProgramRegion = index < len(start.programFunctions) && start.programFunctions[index]
	}
	for index := range program.Classes {
		program.Classes[index].Graph = index < len(start.graphClasses) && start.graphClasses[index]
		program.Classes[index].ProgramRegion = index < len(start.programClasses) && start.programClasses[index]
	}
	if dropped := lowering.resultSitings - start.sitings; dropped > 0 {
		program.Main = droppedStatementSites(program.Main, dropped)
		for index := range program.Functions {
			program.Functions[index].Body = droppedStatementSites(program.Functions[index].Body, dropped)
		}
		lowering.resultSitings = start.sitings
	}
}

func (lowering *lowering) detachableDestructuredMethod(where *ast.Node, field string) bool {
	modules, moduleOrderError := lowering.moduleOrder(lowering.program.Files()[0])
	if moduleOrderError != nil || where.Parent == nil || where.Parent.Parent == nil {
		return false
	}
	proof := destructuredMethodProof{lowering, modules, make(map[*ast.Node]bool)}
	owner := where.Parent.Parent
	if proof.mayReplaceMember(field) && !proof.freshParameterSource(owner) {
		return false
	}
	switch owner.Kind {
	case ast.KindVariableDeclaration, ast.KindParameter:
		return proof.patternSource(owner, field)
	case ast.KindBinaryExpression:
		binary := owner.AsBinaryExpression()
		return binary.Left == where.Parent &&
			binary.OperatorToken.Kind == ast.KindEqualsToken &&
			proof.value(binary.Right, field)
	}
	return false
}

func (lowering *lowering) notYet(node *ast.Node, what string) error {
	return &NotYet{Where: lowering.program.Where(node), What: what}
}

func (lowering *lowering) kindPredicateBody(body, parameter *ast.Node) (string, []*checker.Type, bool) {
	setBody := &kindSetBody{lowering: lowering, parameter: lowering.checker.GetSymbolAtLocation(parameter)}
	if body == nil || setBody.parameter == nil {
		return "", nil, false
	}
	if !setBody.body(body) || setBody.field == "" || len(setBody.members) == 0 {
		return "", nil, false
	}
	return setBody.field, setBody.members, true
}

func (lowering *lowering) kindSetMeets(tag *checker.Type, set []*checker.Type) bool {
	for _, kind := range set {
		if checker.Checker_isTypeAssignableTo(lowering.checker, kind, tag) {
			return true
		}
	}
	return false
}

func (lowering *lowering) kindSetInside(tag *checker.Type, set []*checker.Type) bool {
	// Preserve the singleton rule exactly, including never (an empty K(S)).
	parts := []*checker.Type{tag}
	if tag.Flags()&checker.TypeFlagsUnion != 0 {
		parts = tag.Types()
	}
	for _, part := range parts {
		found := false
		for _, kind := range set {
			if checker.Checker_isTypeIdenticalTo(lowering.checker, part, kind) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// recordLiteralType is the record type a record literal is built as: its slot's, as recordLiteralElement
// reads it, or else the literal's own type.
func (lowering *lowering) recordLiteralType(node *ast.Node) *checker.Type {
	if subjectType := lowering.slotType(node); subjectType != nil {
		if present := lowering.checker.GetNonNullableType(subjectType); lowering.recordElement(present) != nil {
			return present
		}
	}
	return lowering.checker.GetTypeAtLocation(node)
}
