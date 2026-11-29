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
flags and through target (condition 2), and a root only ProjectInfo declares,
read once a user-defined type predicate whose body reads only errorCount
narrows the view to ProjectInfo. `in` is no road to that read: it is refused on
a union of object types before the view is made ("in that narrows a union of
object types"). TestUnionViewStrictLiesStop holds the lies, a build info with
no errorCount and one whose fileNames is 7, to a loud stop before anything
prints on both backends (condition 3), and a root that is 7 to one natively
(condition 4). The kept stop "one object to a union target holding an array
field" left TestUntaggedUnionCastsKeepTheirStops: its shape lowers now, held by
the array-read row here.

A field the members store in different representations stops at its read,
NotYet, "a field read through a union whose members store .<name> in different
representations" (object.go): getPropertyNameFromType's value, its fields
readonly as tsc's are (TestUnionViewStrictReadStops), and the untagged A | B's
shared, which TestUntaggedUnionCastsKeepTheirStops keeps under those words. The
cast's stop moved to the read; reading such a field member by member is
Compiler's question 3, not this head's. The stale twin of value is not pinned:
the stop is in the reading function's own lowering, so no program holding it
lowers, and no lie reaches a read.

Each producer is a top-level TestProduct_UnionViewStrict<Name>Mutant:
t.Parallel(), one buildcache.GoTestMutated build of
internal/lower/interface_cast.go, no subtests and no other assertions.
TestUnionViewStrictMutantsAreCaught runs each pin in its mutant binary, one at
a time, requires exit 1, and requires each listed row's witness line, so a pin
that fails for some other reason doesn't count as a catch. The pins also run
unmutated in union_view_strict_test.go and in the whole internal/lower.

| Mutant | Mutation | Catching test | Catch line in union_view_strict_test.go |
| --- | --- | --- | --- |
| Fallback: view ignores the hand-off and gives legacyView's NotYet | `if !handOff {` to `if true \|\| !handOff {` | TestUnionViewStrictLowers/array_read | 48, `union view strict row array read was refused` |
| Registered: legacyView appends a view source just before it hands off | `return nil, true, l.notYet(node, "checked view field "` to `l.viewSources = append(l.viewSources, viewSource{})` and the same return | TestUnionViewStrictLowers/array_read | 46, `union view strict row array read met the compiler bug` |

Registered is caught by view's own assertion: the length of l.viewSources moved
across the hand-off, so view gives unionViewHandOffRegistered, and the pin's
lowering, which tells that error apart from any other stop by its words, names
it.

Product order: cloud/fast-gate/union-view-strict-product-order.py writes the
two producer rows, each waiting on nothing.
