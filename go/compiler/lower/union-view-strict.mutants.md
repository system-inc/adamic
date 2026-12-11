# Union view strict hand-off (#bvrdq84, Lower's ruling with five conditions)

view (interface_cast.go) sent every union target to legacyView, whose first
field loop holds only scalar fields and stopped on any other field with
"checked view field <name> of type <type>". A non-union target takes the
strict engine (viewSchema, viewContract), which already builds union contracts
and readonly arrays and gives a field it can't build a descriptor of its own,
refused only at a demanded read (#rgrtt32). legacyView now answers a second
value, the hand-off, true only where that first field loop meets a field it
can't hold, and view then builds the view with the strict engine, the same
road below its union branch that every other target takes. Every other stop of
legacyView is returned as before, with the hand-off false.

The hand-off is typed, never a match on legacyView's words (condition 1), so
the two builders can't drift apart through a message. legacyView has registered
nothing when it hands off: view takes the length of l.viewSources, after its
own append, and of l.result.ViewContracts before the call, and a hand-off that
changed either is the compiler bug unionViewHandOffRegistered.

TestUnionViewStrictLowers holds each row to Node on the JavaScript backend and
the sanitized native: tsc's build infos read by errorCount, by
fileNames.length and through a function taking the view, Anon | Ref read by
flags and through target, and getPropertyNameFromType's StringLit | NumberLit,
its fields readonly as tsc's are, read by value for a string and a number
(condition 2), and value's stale twins, flags 1 over the number 5 and flags 2
over the string 'x', each a checked downcast from a declared type whose value
is string | number, printing 5 and x as Node does. A tag that lies about its
member isn't checked by a view of the union: the one read of value is
nameOf's, through StringLit | NumberLit, where value is string | number, and
nothing reads either twin through StringLit or NumberLit, so no view promises
that flags and value agree. The value is read at the representation it holds,
sanitized too (#svtsk2x's hazard, answered). An `as unknown as` pair is no road
to a twin: .ts refuses it at the cast. TestUnionViewStrictLiesStop holds the
lies, a build info with no errorCount and one whose fileNames is 7, to a loud
stop before anything prints on both backends (condition 3). The kept stop "one
object to a union target holding an array field" left
TestUntaggedUnionCastsKeepTheirStops: its shape lowers now, held by the
array-read row here.

The untagged A | B whose shared is a string in A and a number in B stops at
its read, NotYet, "a field read through a union whose members store .shared in
different representations" (object.go), which
TestUntaggedUnionCastsKeepTheirStops keeps under those words: the cast's stop
at legacyView's field moved to the read.

No road reaches a field only one member declares through the union view today,
so condition 4 has no row: `in` is refused on a union of object types before
the view is made ("in that narrows a union of object types"), and a
user-defined type predicate narrowing BundleInfo | ProjectInfo to ProjectInfo
is NotYet at its call ("checked predicate overload target ProjectInfo").

Each producer is a top-level TestProduct_UnionViewStrict<Name>Mutant:
t.Parallel(), one build_cache.GoTestMutated build of
go/compiler/lower/interface_cast.go, no subtests and no other assertions.
TestUnionViewStrictMutantsAreCaught runs each pin in its mutant binary, one at
a time, requires exit 1, and requires each listed row's witness line, so a pin
that fails for some other reason doesn't count as a catch. The pins also run
unmutated in union_view_strict_test.go and in the whole go/compiler/lower.

| Mutant                                                                | Mutation                                                                                                                                                                      | Catching test                        | Catch line in union_view_strict_test.go                     |
| --------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------ | ----------------------------------------------------------- |
| Fallback: view ignores the hand-off and gives legacyView's NotYet     | `if !handOff {` to `if true \|\| !handOff {`                                                                                                                                  | TestUnionViewStrictLowers/array_read | 42, `union view strict row array read was refused`          |
| Registered: legacyView appends a view source just before it hands off | `return nil, true, lowering.notYet(\n\t\t\t\tnode,\n\t\t\t\t"checked view field "` to `lowering.viewSources = append(lowering.viewSources, viewSource{})` and the same return | TestUnionViewStrictLowers/array_read | 40, `union view strict row array read met the compiler bug` |

Registered is caught by view's own assertion: the length of l.viewSources moved
across the hand-off, so view gives unionViewHandOffRegistered, and the pin's
lowering, which tells that error apart from any other stop by its words, names
it.

Product order: go/command/steward/policy/union-view-strict-product-order.py writes the
two producer rows, each waiting on nothing.
