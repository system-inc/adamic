# Mutants for the generator fixtures (#qk8rztp S1c)

Each mutant is one exact edit, run on the Mac with `ADAMIC_GATE_UNCACHED=1` against
`TestGeneratorsAgreeWithNode` (go/tests/oracle/generators_test.go) unless it names another test, then
put back from the commit. "Red" names the fixtures that went red and how. On the Mac the leak check is
the counted build (allocations against frees); LeakSanitizer is the box's.

| Mutant | Edit | Red |
|---|---|---|
| Kill without `NULL` (M-c) | runtime/generator.c, `adamic_generator_kill`: the `cell->value.reference = NULL;` line dropped | every fixture but drop_start.a, ASan heap-use-after-free at finish or the drop walk; return_from_loop.a prints freed bytes natively |
| Throw leaves `frame->error` in place | native/generator.go, the throw terminal: `frame->error = NULL;` dropped, so finish releases the error the step's caller then reads | uncaught.a, split.a, body_throw.a, ASan heap-use-after-free; split.a prints `caught caught fore the yield` natively |
| The step's thrown test removed | native/generator.go, `generatorNext`: `checkThrown` never emitted | uncaught.a prints `1`, `after` and exits 0; split.a prints `after` with no catch and leaks 2 values; body_throw.a prints `consumed` where Node catches |
| `ResumeMayThrow` forced false | lower/exceptions.go: the generator arm of the fixed point never sets it | the same three, the same way |
| The entry's parameter retain dropped | native/generator.go, the entry: `adamic_retain(...)` around a reference parameter dropped | retained_param.a (`sy again sy again` natively, ASan use after free), and seven more under ASan |
| The kill set takes every counted cell (Diagnostics' must 2) | native/generator.go: the live test made always false | every fixture but drop_start.a, which never resumes: UBSan null member access on resume; also TestGeneratorKillSetReleasesOnlyDeadCells (go/compiler/native) |
| The kill set skipped (M-b) | native/generator.go: the `adamic_generator_kill` line not emitted | green here, as Memory ruled: the drop walk frees a dead cell either way, so it's a counts row, which regenerates only on Linux. Red in TestGeneratorKillSetReleasesOnlyDeadCells (go/compiler/native), which reads the resume |
| The drop walk frees nothing before the first step | runtime/generator.c, `adamic_generator_free_children`: cells skipped while status is start | drop_start.a, a counted leak of 2 |
| The drop walk frees nothing while suspended | the same walk, cells skipped while suspended | return_from_loop.a, break_map.a (9), labeled_exit.a, consumer_throw.a, counted leaks |
| A scope exit skips the generator | native/emit_ownership.go, `releaseScopes`: a name ending `_generator` not released | every fixture that finishes but drop_start.a, a counted leak of at least the frame |
| A labeled exit skips the generator | native/labels.go, `labeledJump`: the same filter, on a labeled break or continue only | labeled_exit.a alone, a counted leak of 10 |

Wave 2, run against the six fixtures it added:

| Mutant | Edit | Red |
|---|---|---|
| Throw leaves `frame->error` in place (Diagnostics' must 3) | as above | first_throw.a prints `RangeError: RangeError: ` and freed bytes natively; it and uncaught_spread.a and uncaught_from.a, ASan heap-use-after-free |
| `ResumeMayThrow` forced false | as above | uncaught_spread.a and uncaught_from.a print `1`, `after` and exit 0; first_throw.a prints an empty line where Node catches, and leaks 2 |
| The step's thrown test removed | as above | green on all six. The collect helper is a function whose body can throw, so its caller tests the pending exception after the helper's call, and the helper's partial array is let go of there; the test inside the helper only stops it pushing sooner. The `ResumeMayThrow` row is the one that reaches the caller's test |
| A for-of routes a declared iterator by type | lower/object.go, `forOf`: the generator arm skipped for a call typed SetIterator or MapIterator | declared_iterators.a, which then stops NotYet (planIteration's generator arm), never compiling as a Set's iterator |
| A spread routes a declared iterator by type | lower/collections.go, `iterated`: the same, so libraryIteratorElement reads the call's declared type | declared_iterators.a, NotYet at the call (the call guard in expression.go) |
| Array.from routes a declared iterator by type | lower/from.go, `arrayFrom`: the same | declared_iterators.a, NotYet at the call |

The other wave 2 pins have their mutants in their tests: generatorStepped taken out of each void
rule (TestGeneratorVoidReturnIsNeverReadBySpreadOrArrayFrom, go/compiler/lower), the consumer's
generator local given a checker type (TestNoSlotTheIteratorArmWalksHoldsAGenerator), the return
arm's word put back to `resumed` (TestGeneratorRuntimeReturnWhileRunning, go/compiler/native), and
the resume emitted with no source lines (TestDebugGeneratorSourceLines, go/compiler/native).

Two mutants the brief names don't apply to this slice:

- **IterationCell's references flag false (M-f).** A generator's frame never holds an IterationCell:
  NormalizeAsync marks one only for a captured loop binding, and lowering stops a generator whose
  body a closure captures (generators.go, checkGeneratorBody). The flag's branch in generator.go's
  `counted` is unreachable, so the mutant is equivalent. It becomes live when S3 lets a closure
  capture a frame cell.
- **The done test ordered before the thrown test.** The thrown test is part of the step's own
  statement and the done test is the next statement, so the only reordering that changes anything
  puts the test after the loop's `break`, which is the thrown test removed for the step that threw.

Wave 3 (S2a, generic generators lowered per instance), run against the three fixtures it added:

| Mutant | Edit | Red |
|---|---|---|
| Every instance shares one key | lower/generic.go, `instantiateFunctionSignature`: `key += "," + lowering.genericTypeKey(concrete)` made `key += ","`, so a second instantiation reuses the first's function | generic.a alone, NotYet at 15:11: the number for-of finds the string instance, held differently from what it yields. The other two instantiate one generator once |
| The entry's retain of a closure parameter dropped | native/generator.go, the entry: `if of.IsReference() {` made `if of.IsReference() && of != ir.Closure {` | generic_map.a, ASan heap-use-after-free in the resume, reading the mapper `ending` made, which nothing but the frame held; and generic_throw.a, whose named mapper's value adapter is released once too often. No fixture before these passed a function to a generator |
| A call through a function value never throws | lower/exceptions.go, `throwsOut`: `ir.CallClosure` taken out of its arm, so a generator whose body throws only through its mapper isn't `ResumeMayThrow` | generic_throw.a alone, natively and sanitized: prints `consumed` and an empty line where Node catches, and leaks 2 |

The lowering's own pins have their mutants in their tests (go/compiler/lower): generatorCallee's
generic arm taken out (TestGenericGeneratorsLowerPerInstance and every road row), call()'s generator
guard at the generic branch taken out (TestGenericGeneratorRoadsAreNotYet's value rows, two of them
on checkGeneratorRoads' compiler bug), and the walk stopping a generic generator before the void
rules (the void instantiation row of TestGeneratorVoidReturnIsNeverReadBySpreadOrArrayFrom, which
must be a void rule's refusal). The forms' stops at lowering, once rule 2500 is gone, have theirs in
TestGeneratorFormsStopAtLowering and TestUninstantiatedGenericGeneratorsAreWalkedButNotLowered. Two
mutants read by testing are equivalent on these
programs: generatorStepped reading `T` from the declaration (the spread's array is `void[]`, refused
whatever the exemption says), and generatorSignature reading its result without `concrete`
(representation reads a bare `T` through the instance's substitution; only an unread instance's
words change, `T` for `unknown`, red on that row alone).

Wave 3b (Lower's and Compiler's pins on an unused class, after rule 2500 went), each one exact line,
run by `s2a-proof.sh` with the one test it must turn red:

| Mutant | Edit | Red |
|---|---|---|
| The walk skips a module's classes | lower/refusals.go, `refuse`: `module.AsNode().ForEachChild(visit)` (the line after `lowering.refusal.deferred = nil`) made to skip a `ClassDeclaration` | TestUnusedClassGeneratorMethodIsStillWalked: the any cast in the unused class's generator method is never judged, and the program lowers |
| signature lets a generator method through | lower/functions.go, `signature`: `if !loweredGenerator(declaration) {` made `if false && !loweredGenerator(declaration) {` | TestGeneratorMethodUseIsDecidedAcrossModules (the dropped rows compile, the for-of rows stop in other words) and the used half of TestGeneratorMethodBothWays |
| The overload check taken out | lower/functions.go, `signature`: `if implementation := generatorImplementation(declaration); implementation != nil {` made `...; false && implementation != nil {` | TestOverloadedGeneratorMethodStopsAtItsImplementation (f): the first overload is written as an ordinary method and stops in other words |
| signature lets an object literal's generator method through (e) | as the second row | TestGeneratorFormsStopAtLowering's object literal method rows: the dropped ones compile, the for-of ones stop in other words |
| The walk stops every generator method | lower/refusals.go, `asyncGeneratorRefusal`: `if asyncGenerator(node) {` made `if asyncGenerator(node) \|\| generatorDeclaration(node) && node.Kind == ast.KindMethodDeclaration {` | unused_class.a, refused before its static block can run, and the unused half of TestGeneratorMethodBothWays |

S2b-1a (new Map and new Set of a generator's call), each one exact line, run by `s2b1a-proof.sh`
with the one test it must turn red:

| Mutant | Edit | Red |
|---|---|---|
| The pair's key and value swapped | lower/generators.go, `generatorPairTypes`: `return key, value, keyKnown && valueKnown` made `return value, key, keyKnown && valueKnown` | new_map.a, NotYet: its `[string, number]` pairs read as held otherwise than the Map's |
| The step's throw never tested | lower/exceptions.go: the generator arm of the fixed point made `if false && functions[index].Generator && ...`, so no step is `ResumeMayThrow` | new_map_throw.a: the throw is never seen, the Map is built from the two pairs before it and printed |
| The collected pairs not let go of | native/emit_ownership.go, `releaseScopes`: a local whose name ends `_collected` not released | new_map_throw.a, a counted leak of the half-built Map, the pairs the helper had collected when the step threw |
| The helper's generator not let go of on the throw exit | native/exceptions.go, `jumpThrown`: a function's throw exit, `nativeEmitter.releaseScopes(nativeEmitter.functionDepth)`, made, in a `collect_generator` helper only, to skip the local whose name ends `_generator` (the scopes trimmed of it for that one call) | new_map_throw.a, a counted leak of the frame the helper held when the step threw, the label it was building still in it (and under LeakSanitizer on the box) |
| new Set doesn't route a generator by origin | lower/collections.go, `iterated`: its generator arm, `} else if isGenerator {`, made `} else if false && isGenerator {` | new_set.a, NotYet as destructuring (planIteration's generator arm) |
| The collected pairs dropped | lower/generators.go, `newMapFromGenerator`: the MapNew made from an empty array, its pairs unused | TestNewMapAndNewSetStepAGeneratorsCall (go/compiler/lower), and new_map_entries.a prints an empty Map |
| generatorPairTypes' tuple test taken out | lower/generators.go: `if len(arguments) == 0 \|\| !checker.IsTupleType(arguments[0]) {` made `if len(arguments) == 0 {` | TestNewMapOfAGeneratorsCallStopsWhereItsYieldsArentItsPairs, its union row |
| newMapFromGenerator's held-otherwise test taken out | lower/generators.go: `if pairKey != key \|\| pairValue != value {` made `if false && (pairKey != key \|\| pairValue != value) {` | TestNewMapOfAGeneratorsCallStopsWhereItsYieldsArentItsPairs, its held-otherwise row |

S2b-1c (new Map and new Set as stepped consumers, Adamic's ruling on #qk8rztp), each one exact line,
run by `s2b1c-proof.sh` with the one test it must turn red:

| Mutant | Edit | Red |
|---|---|---|
| The new Map and new Set arm dropped | lower/generators.go, `steppedSite`: `case parent.Kind == ast.KindNewExpression &&`, with `lowering.collectionConstructor(parent) &&` and the rest of its tests on the lines after it, made `case false && parent.Kind == ast.KindNewExpression &&` | new_map_plain.a and new_set_plain.a, refused again by the void rules; TestGeneratorVoidReturnIsNeverReadByNewMapOrNewSet's lowering rows |
| Widened to any Generator-typed expression at a stepped site | lower/generators.go, `generatorStepped`: its first test, `if node.Kind != ast.KindCallExpression {`, made to return `steppedSite` and a Generator type for any expression | TestGeneratorVoidReturnIsNeverReadByNewMapOrNewSet's stored rows, which reach lowering and stop there instead of a void rule |
| The yielded-type test dropped | lower/generators.go, `generatorStepped`: `return len(arguments) == 3 && !lowering.isVoidValue(arguments[0]) && !lowering.holdsVoid(arguments[0])` made `return len(arguments) == 3` | TestGeneratorVoidReturnIsNeverReadByNewMapOrNewSet's void rows: the void-yielding Set and both void pairs reach lowering |
| The constructor judged by its name | lower/generators.go, `collectionConstructor`: the library-symbol test made a name test | TestGeneratorVoidReturnIsNeverReadByNewMapOrNewSet's user-class row |
| steppedSite sees through a cast | lower/generators.go, `steppedSite`: `for site.Parent != nil && site.Parent.Kind == ast.KindParenthesizedExpression {` made to climb an `AsExpression` too | survives, equivalent: on Pupa (job 01M6N04CHA7P2ZCMK8M0AV6NDP) the cast row stops before any void rule judges the call, so seeing through the cast admits nothing. The row is held by its own stop, not by this mutant |

S2b-1b (a view stepped in a generator's body: tsc's mapIterator and mapDefinedIterator over a
collection's iterator), each one exact line, run by `s2b1b-proof.sh` with the one test it must turn
red:

| Mutant | Edit | Red |
|---|---|---|
| The held iterator's frame cell not counted | native/generator.go, `generatorFunction`'s `counted`: `return nativeEmitter.program.Locals[local].IterationCell \|\|`, with `nativeEmitter.program.Locals[local].Type.IsReference()` on the line after it, made to answer false for a local whose name starts `iterator` (the view's held iterator, libraryIteratorLoop's local) | map_iterator_entries.a and map_defined_iterator.a: the cell is never released at finish or by the drop walk, a counted leak of the iterator, its next closure and its state, and of the collection the state keeps (and under LeakSanitizer on the box) |
| The view arm skipped | lower/object.go, `forOf`: `if held, isView := lowering.iterableViewElement(iterated); isView {` made `...; false && isView {` | map_iterator_entries.a, NotYet "for...of over an object" at its for-of; map_defined_iterator.a is held as a union and still lowers |
| The union view arm skipped | lower/object.go, `forOf`'s union case: `held, isView := lowering.iterableViewElement(iterated)` followed by `; isView = false` | map_defined_iterator.a, NotYet "for...of over a union of differently held members" |

S2c-1 (a generator's call into a one-read Iterable<T> parameter), each one exact line, run by
`s2c1-proof.sh` with the one test it must turn red:

| Mutant | Edit | Red |
|---|---|---|
| The one-read check dropped | lower/iterable_views.go, `generatorParameter`: `if !hand && uses.reads != 1 {` made `if false && uses.reads != 1 {` | TestGeneratorIntoAnIterableParameterStopsOnEveryOtherRoad (go/compiler/lower): the typeof, labeled-break, identity and default rows compile (a hand-driven next is refused earlier, by unbound-method) |
| Widened to a stored generator | lower/expression.go, `call`'s plain generator arm: `if lowering.iterableArgument(node) {` made `if true {` | the same test's stored-generator row: the stored call goes through IterableOf into a local, and checkGeneratorRoads says so as a compiler bug instead of the stored-generator stop |
| The close at the break dropped | native/emit_ownership.go, `releaseScopes`: the `adamic_iterator_close` line made `(void)` of the local | view_outer_loop.a, natively: the second and third passes resume the generator and print its next values, where Node prints nothing |
| The dispatch's generator arm removed | lower/iterable_views.go, `dispatchView`: `Condition: ir.IsGenerator{Value: held},` made `Condition: ir.BooleanConstant{Value: false},` | every fixture a generator feeds a view (array_from_view.a, elementwise_view.a, view_outer_loop.a, view_throw.a, view_mixed.a): a generator is no collection's iterator, so the loud default panics, a compiler bug naming the site |
| The dispatch's collection arm removed (S2c-1 commit 2) | the same function: `Condition: ir.IsCollectionIterator{Value: held},` made `Condition: ir.BooleanConstant{Value: false},` | view_mixed.a: its Map's keys() reach the loud default, which panics |
| The dispatch's next count back to the old equality (Lower's must) | lower/generators.go, `checkGeneratorRoads`: `if nexts[local] != collectionTests[local] \|\| reads[local] != stepped[local]+nexts[local] {` made `if reads[local] != stepped[local]+nexts[local] {` | TestGeneratorRoadsRefuseAnotherNextOfADispatchedLocal: a dispatched local with a second next passes. The program's own `xs.next()` rows still stop, at the unbound-method refusal, before any view |
| The collection test made always true | the same line made `Condition: ir.BooleanConstant{Value: true},` | not equivalent, as first written here: red on the box (Golem, S2c-1 commit 2's run), as a compiler bug. With the test gone, the collection arm's read of next has no collection test beside it, and checkGeneratorRoads' one-next-per-collection-test count (Lower's must) stops the compile. The generator test still runs first, so no generator is ever stepped as a collection's iterator |
| The union arm's cast kept checked (S2c-1 commit 3) | lower/iterable_views.go, `dispatchView`: `if view.iterated.Type() == ir.Union {` made `if false {` | builder_state_strings.a and view_string_items.a: the union view keeps S2b-1b's checked Object unbox, whose tag test stops on the generator (its message, "a view over an iterable held something other than a collection's iterator") before the dispatch can step it |
| Narrow's checked Object arm widened to admit a generator, for every caller | native/union.go, `narrow`: the Object arm's shape test, `shape = fmt.Sprintf(" \|\| adamic_record_is((const adamic_object *)%s)", value)`, made to let a generator kind through | TestCheckedObjectUnboxAdmitsOnlyAnObject (go/compiler/native), which reads the C a checked Object unbox emits. No oracle fixture can catch it: a proven program never hands that unbox a generator, which is why the union arm casts instead of widening it |
| IterableOf counted fresh | native/region.go, `freshValue`: IterableOf's `return false` made `return true` | TestIterableOfIsNeverFresh (go/compiler/native) |
| A for-of head not counted as a write (Lower's must) | lower/local_uses.go: `"ForOf.Local": {role: localWrite},` made `{why: "mutant: no local"}` | TestLocalUseCountSeesEveryWrite (go/compiler/lower): the for-of head row counts no write |
| A pattern's binding left unclassified | lower/local_uses.go: the `"Binding.Local"` entry taken out | TestLocalFieldsClassifyEveryIntField: Binding.Local holds an int and isn't listed |
| checkGeneratorRoads' count ignored (Compiler's guard) | lower/generators.go: `if counted != allowed {` made `if false && counted != allowed {` | TestGeneratorRoadsRefuseAGeneratorBoxedOrCastIntoAnObject: a generator boxed or cast into an Object slot passes |

q3's retain around a step and a return (runtime/generator.c) has no mutant row: no program reaches
it yet, since no slot but the consumer's holds a generator, so nothing a resume runs can let go of
the last holder. It becomes live with stored generators (S2c-4 on).

S2c-3 (a generator's call into an `Iterable<T> | undefined` parameter, tsc's firstOrUndefinedIterator),
each one exact line, run by `s2c3-proof.sh` with the one test it must turn red. Not yet run on a box:
the Red column says what each must do.

| Mutant | Edit | Red |
|---|---|---|
| The undefined-test exemption removed | lower/iterable_views.go, `generatorParameter`: `if undefinedTestOf(node, parameter) {` made `if false && undefinedTestOf(node, parameter) {` | first_or_undefined.a: the parameter's undefined test counts as a read, and it stops NotYet, "read 2 times" |
| The exemption widened to a null test | lower/local_uses.go, `undefinedTestOf`: `if !isTest {` made to take an `ir.IsNull` of the read as a test too | TestNullishIterableParameterStopsOnEveryOtherRoad (go/compiler/lower): the null-test row lowers |
| The door widened to `\| null` | lower/generators.go, `iterableParameter`: `if member.Flags()&checker.TypeFlagsUndefined != 0 {` made to count `TypeFlagsNull` too | the same test's `\| null` row: it reaches the one-read rule, whose null test counts, and stops "read 2 times" instead of at the call |
| The union-held slot let through | lower/iterable_views.go, `generatorParameter`: `case l.generatorArguments[of.Site-1].nullable && ...:` made `case false && ...:` | the same test's `Iterable<string> \| undefined` row: it no longer stops as held as a union |
| The door's nullable arm shut | lower/generators.go, `iterableParameter`: `return nullable, nullable` made `return false, false` | first_or_undefined.a: its generator's call is no longer an argument the door admits nor a stepped site, so it stops, refused by the void rules for its `void` TReturn or, if they let it by, not yet as a generator used other than by a consumer |
| The exemption widened to any ir.IsUndefined (Lower's condition 3) | lower/local_uses.go, `undefinedTestOf`: `return isRead && read.Local == local` made `_, _ = read, isRead; return true` | TestNullishIterableParameterStopsOnEveryOtherRoad's conditional row, `(pick ? items : undefined) !== undefined && items !== undefined`: the read inside the conditional goes uncounted, and it lowers |
| The dispatch's holder declared with the bare read (S2c-3 commit 2) | lower/iterable_views.go, `dispatchView`: `rewritten = true` followed by `if read, isRead := iterableViewRead(view.iterated); isRead { declared.Value = read }` | TestNullishViewHolderKeepsItsDefinedCheck (go/compiler/lower): the holder is declared with an ir.Read, not the ir.Defined that keeps the narrowing's `NULL` check |
| The views map missing a read through ir.Defined (S2c-3 commit 2) | the same file, `checkGeneratorArguments`: `if read, isRead := iterableViewRead(view.iterated); isRead {` made `if read, isRead := view.iterated.(ir.Read); isRead {` | first_or_undefined.a and nullish_view_tests.a: the parameter's for-of reads it through ir.Defined, so it isn't mapped as a view, and they stop NotYet, "whose one use isn't a for-of over it" |
| The proof stopping at ir.Defined (S2c-3 commit 2) | the same file, `checkIterableViews`: `reaches := graph.ReachingAllocations(proven)` made `_ = proven; reaches := graph.ReachingAllocations(view.iterated)` | TestIterableViewsAgreeWithNode, nullable_values.a: NotYet, "a view over an iterable of unproven origin (a value made by Defined)"; the generator fixtures through a nullable parameter too |

S3a (a function* nested in an ordinary function's body, made through its parent's closure), each
one exact line, run by `s3a-proof.sh` with the one test it must turn red. Not yet run on a box: the
Red column says what each must do.

| Mutant | Edit | Red |
|---|---|---|
| The entry's retain of the carrier dropped (Memory's must) | native/generator.go, the entry: `frame->self = adamic_retain(self);` made `frame->self = self;` | nested_carrier_temporary.a: the arrow's carrier, a closure made for the call and released when its statement ends, is read by the resume after, ASan heap-use-after-free; its dropped call releases the carrier twice |
| finish forgets the carrier | runtime/generator.c, `adamic_generator_finish`: the `adamic_release(self);` after `generator->self = NULL;` made `(void)self;` | every nested fixture that completes, a counted leak of the carrier at completion; TestGeneratorRuntimeFinishSelf (go/compiler/native) carries the same mutant |
| The drop walk skips the carrier | runtime/generator.c, `adamic_generator_free_children`: `if (generator->self != NULL) { drop(generator->self); }` made `(void)0;` | nested_hoisted.a and nested_carrier_temporary.a, whose calls dropped as statements leak their carrier; nested_early_break.a's break and return; TestGeneratorRuntimeDropSelf carries it too |
| The guard's condition made false (Compiler's guard) | lower/generators_nested_test.go, `capturedGenerators`: `if (declared.Captured \|\| declared.EnvironmentCell) && declared.Type == ir.Generator {` made `if false {` | TestNoCapturedOrEnvironmentLocalCanHoldAGenerator: its control, a captured Generator local, goes unseen |
| The captured-write stop dropped (Lower's term 3) | lower/generators.go, `nestedGeneratorWrites`: `if count.writes != 0 {` made `if false {` | TestNestedGeneratorRoadsAreNotYet's write rows lower |
| The CallClosure arm lets no operand escape | fresh/fresh.go: `return analysis.call(analysis.operands(expression), expression.Returns)` made `return analysis.call(nil, expression.Returns)` | TestNestedGeneratorCallHoldsWhatItsFrameHolds (go/internal/fresh): the step's write into the Box handed to the generator is proven |
| A suspending callee's carrier not counted as kept | native/region.go, `environmentCalleeEscapes`: `if plan.program.Functions[target].Suspends() {` made `if plan.program.Functions[target].Async {` | TestEnvironmentPlacementNestedGenerator (go/compiler/native): the parent's environment reads stack. No oracle fixture sees it, since every S3a consumer is done with the frame before its parent returns |
| A sibling's carrier made instead of its own | lower/generators.go, `nestedGeneratorCall`: `carrier = ir.ClosureSelf{}` made `carrier = ir.MakeClosure{Function: function}` | TestNestedGeneratorsLower: the sibling's carrier reads made |
| checkGeneratorBody's NestedFrame clause dropped | lower/generators.go: `if function.NestedFrame \|\| function.FrameIdentity != 0 {` made `if function.FrameIdentity != 0 {` | TestNestedGeneratorRoadsAreNotYet's named-function row: it still stops, at the write count, which reaches bump by containment, but in that stop's words, not "declaring a nested function" |
| The write count's containment reduced to the generator's own body (Compiler's rule) | lower/generators.go, `nestedGeneratorWrites`: `if declaredWithin(node, declaration) {` made `if false && declaredWithin(node, declaration) {`, which still uses node | the same test's object literal getter row lowers: the getter is a function of its own, declared within the generator |
| The write count's helper edge dropped | the same function: the MakeClosure test of a helper with no declaration given `&& false` | the same test's prefix update row lowers: `++n`'s value is a helper lowering makes, with no declaration |
| loweredGenerator says no nested generator | lower/generators.go: `return topLevel \|\| nestedGenerator(node)` made `return topLevel` | TestNestedGeneratorsLower, and every nested fixture: each stops at its declaration, declared inside a function or a block |

S3b (an anonymous function* written in place and called, a closure of its own whose carrier is made
for the call), each one exact line, run by `s3b-proof.sh` with the one test it must turn red. Not yet
run on a box: the Red column says what each must do.

| Mutant | Edit | Red |
|---|---|---|
| The entry's retain of the carrier dropped (Memory's must) | native/generator.go, the entry: `frame->self = adamic_retain(self);` made `frame->self = self;` | in_place_capture.a: the for-of's carrier, made for the call and released when its statement ends, is read by the resume after, ASan heap-use-after-free; the Iterable<T> argument's and the dropped call's carriers are released twice |
| The exemption keyed on any function expression (Adamic's mutant a) | lower/generators.go, `generatorStepped`: `if !generatorInPlace(callee) {` made `if callee.Kind != ast.KindFunctionExpression {` | TestInPlaceGeneratorVoidExemptionIsPlacedByItsBody (go/compiler/lower): an ordinary function written in place returning a `Generator<number, void>` reaches lowering instead of the void rules' refusal |
| The body check dropped (Adamic's mutant b) | the same line made `if ast.IsIdentifier(callee) {`, so any callee but a name is exempt | the same test: the comma's, the conditional's and the optional call's rows reach lowering |
| The per-node cache bypassed (Compiler's) | lower/generators.go, `inPlaceGenerator`: the cache read given `&& false` | TestInPlaceGeneratorIsLoweredOncePerSite: the second ask of one site is lowerInPlaceGenerator's compiler bug |
| generatorTitle returning the declaration's name (Lower's) | lower/generators.go: `return declaration, "a generator written in place"` made `return declaration.Name(), ...` | TestInPlaceGeneratorDeclarationStopsNameTheExpression: every stop on the declaration panics on a nil name, but the captured local's, which points at the local |
| calledInPlace taking an optional call | lower/generators.go: `if call.Expression != callee \|\| call.QuestionDotToken != nil {` made `if call.Expression != callee {` | TestInPlaceGeneratorRoadsAreNotYet's optional row stops as a generator called optionally; the void test's optional row reaches lowering |
| calledInPlace climbing a comma | lower/generators.go: its parentheses loop also climbing a `BinaryExpression` | TestInPlaceGeneratorRoadsAreNotYet's comma row stops in the written-in-place words, not as a generator written as an expression |
| The in-place collect stop dropped | lower/generators.go, `collectGenerator`: `if lowering.result.Functions[function].Closure {` given `&& lowering.result.Functions[function].NestedParent != 0` | TestInPlaceGeneratorRoadsAreNotYet's spread, Array.from and new Set rows reach the collect helper, which can't take a carrier, and panic there |
| loweredGenerator says no generator written in place | lower/generators.go: `return topLevel \|\| nestedGenerator(node) \|\| generatorInPlace(node)` made `return topLevel \|\| nestedGenerator(node)` | TestInPlaceGeneratorsLower, and every in_place_ fixture: each stops at its signature as a generator written as an expression |
| The carrier stamped a Program member | lower/generators.go, `nestedGeneratorCall`'s in-place arm: `carrier = ir.MakeClosure{Function: function}` given `ProgramRegion: true` | TestProgramRegionInPlaceGeneratorCarrierIsNoMember (go/compiler/lower) |

S3c-1 (a generator's call handed into the one-read Iterable<T> parameter of a nested callee, whose
call is a CallClosure), each one exact line, run by `s3c-proof.sh` with the one test it must turn
red. Rows 1, 3, 4 and 5 went red on Codex 6af3fa67-a4e8-8191-abed-203b433f002b at 6a0cd7c2 (log at
emit/generators-s3c1-proof deb179c3, proof/s3c/mutants.log); row 2 is unit-only. Row 6, respelled below to compile, went red on Codex
6af40706-c860-8191-a7f3-df9339711020 at 8d4f1131 (log at emit/generators-s3c1-m6 17aa75cc): all eleven of
TestNestedIterableCalleeLowers' rows stop, the plain function* rows at the void rules and the rest at the generator's
own stop.

| Mutant | Edit | Red |
|---|---|---|
| onlyCalledDirectly answering yes for a closure also passed as a callback (Lower's mutant, Language's road 1) | lower/view_flow.go, `onlyCalledDirectly`: `return calls.candidates[function] && !calls.escapes[function] && calls.uses[function] == calls.accounted[function]` made `return calls.candidates[function] && !calls.escapes[function]` | TestNestedIterableCalleeRoadsAreNotYet's two road 1 rows lower where they must stop as a view of unproven origin; TestOnlyCalledDirectlyIsTheViewProofsAlone's passed row |
| The nested arm taking a call ClosureTargets doesn't bound to one function (Adamic's ruling 2) | lower/iterable_views.go, `iterableCallTarget`: `if targets.Unknown \|\| len(targets.Functions) != 1 {` made `if false {` | TestNestedIterableCalleeIsExactlyOneBody's function value row: an Unknown call answers one body, or panics reading the target an Unknown answer doesn't have. No lowered program reaches it, since iterableCallee admits only a name that resolves to a function declaration, and ClosureTargets bounds no call to two functions today, so this unit test is the line's pin |
| The guard blind to nested callees (Compiler's guard) | lower/generators_nested_test.go, `capturedGenerators`: `arguments, targets = call.Arguments, program.ClosureTargets(call).Functions` made `_ = call` | TestNoCapturedOrEnvironmentLocalCanHoldAGenerator: its nested callee control, a parameter a CallClosure hands a generator into made captured by hand, goes unseen |
| The exemption read by the shared graph (Compiler's scope) | lower/view_flow.go, `newAllocationFlowGraph`: `return collectAllocationFlowGraph(program, nil)` made `return collectAllocationFlowGraph(program, closureCallsOf(program))` | TestOnlyCalledDirectlyIsTheViewProofsAlone: the shared graph's rows read a nested function's parameter known |
| The one-read rule skipped for a nested callee | lower/iterable_views.go, `checkGeneratorArguments`: in the `ir.CallClosure` case, `call, arguments = made, made.Arguments` made `_ = made` | TestNestedIterableCalleeRoadsAreNotYet's road 2 row lowers, its second read of the parameter uncounted |
| iterableCallee's nested arm taken out | lower/generators.go, `iterableCallee`: `nested := declaration.Parent.Kind == ast.KindBlock && ast.IsFunctionLike(declaration.Parent.Parent)` made `nested := false && ast.IsFunctionLike(declaration.Parent.Parent)` (the first spelling, dropping `!nested` from the test below, left nested unused, which Go refuses: Codex 6af3fa67) | TestNestedIterableCalleeLowers, every row, the plain function* rows refused by the void rules (adamic/no-void); every nested_callee_ fixture |

S2c-4-1 (a generator's call stored in a `const` of a function and read once by a consumer, the read
a move of the frame out of the local), each one exact line, run by `s2c4-proof.sh` with the test it
must turn red. Not yet run on a box: the Red column says what each must do. Rows 1, 3 and 4 edit
native/reuse.go's `moveOut`, which reuse's `handOver` shares, so reuse fixtures may go red beside the
named one; the named one is the row's pin.

| Mutant | Edit | Red |
|---|---|---|
| The move becomes a retain (Memory) | native/reuse.go, `moveOut`: `nativeEmitter.line("%s %s = %s;", cType(read.Of), moved, variable)` made `nativeEmitter.line("%s %s = adamic_retain(%s);", cType(read.Of), moved, variable)` | TestGeneratorsAgreeWithNode/stored_for_of.a: leaked, the local's own count of each frame lost when the local is left `NULL` (pin 2's leak check) |
| Two reads admitted (Compiler and Adamic) | lower/generators_stored.go, `storedGeneratorRead`: `if len(references) != 1 {` made `if len(references) == 0 {` | TestStoredGeneratorRoadsAreNotYet's two reads row lowers. Run by hand through the oracle (the row's program as a fixture under testdata/generators), natively and under ASan the second for-of steps the `NULL` the first left in the local, a SEGV, where Node prints 0, 1 and 2 once and nothing for the second pass; the JavaScript backend agrees with Node, so only native disagrees |
| The local released at its scope's end after the move (Memory) | native/reuse.go, `moveOut`: `nativeEmitter.line("%s = NULL;", variable)` made `_ = variable` | TestGeneratorsAgreeWithNode/stored_for_of.a, sanitized: ASan heap-use-after-free or double free, the const's release at its scope's end freeing a frame the for-of's local already let go of (pin 2 under ASan) |
| The move decided statically, not at the read (Language) | native/reuse.go, `moveOut`: `nativeEmitter.line("%s = NULL;", variable)` made `for scope := range nativeEmitter.scopes { nativeEmitter.scopes[scope] = slices.DeleteFunc(nativeEmitter.scopes[scope], func(held string) bool { return held == variable }) }` | TestGeneratorsAgreeWithNode/stored_untaken.a: leaked, with the flag false the read never runs and the const's release, taken out of its scope where the read was emitted, never lets go of the frame (pin 5's leak check). stored_for_of.a stays green: on its paths the read always runs |
| The loop containment dropped (Compiler) | lower/generators_stored.go, `storedGeneratorRead`: `), ast.IsClassLike(at), at.Kind == ast.KindClassStaticBlockDeclaration, ast.IsIterationStatement(at, false):` made `), ast.IsClassLike(at), at.Kind == ast.KindClassStaticBlockDeclaration:` | TestStoredGeneratorRoadsAreNotYet's two loop rows, Compiler's two passes over it and an argument in a loop it isn't declared in, lower |
| The backstop's moves check taken out | lower/generators.go, `checkGeneratorRoads`: `if reads[local] != count {` made `if false {` | TestStoredGeneratorLocalIsReadOnlyByItsMoves: its control, a stored generator's local stepped directly, passes the backstop |

trace_in_place.a and trace_named.a (#7wn0t67) hold go/internal/flow's trace across a yield, the JavaScript backend
parking a traced generator at each one; their mutants are in go/internal/flow/generator_trace.mutants.md, against
TestFlowGeneratorsTraced. Here they agree with Node as every fixture does.
