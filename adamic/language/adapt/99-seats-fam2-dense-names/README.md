# Family 2 dense names

Compiler placed this family 2 site on #bbssdcy on Nov 30, 2026 at
11:48:49Z and gave the go at 12:26:29Z after reading the count.
The refusal is at checker.ts:14237:38 in the first tryAddToSet call.
The one assertion is on the preceding names[i] read at :14236:34.

As in 31-indexed-reads-checker, `!` is a loud required-value check
in Adamic and erased syntax on Node. It adds a failure path at this
read if it produces undefined. Stock TypeScript 6.0.3 emits identical
JavaScript. The hatch count increases by one, requiring Compiler's
accept after a reader. This sits outside the self-accept tier.

Invariant: fresh map output holds one __String per index and the loop
reads within its length.

## Value count

Compiler's acceptance count comes from the complete whole-lane oracle
from big-casts-census-slice4 round 08 at a45dc6bb. Four workers flushed
one record each. Across 106,367 tests there were 692 loop entries,
1,168 reads and 0 undefined reads. The oracle had 106,366 passing,
1 failing and 0 pending. Install took 3.976 s, build 25.188 s,
tests 359.947 s and the oracle wall was 389.261 s.

The planted deletion on signatureHelpExpandedRestTuples.ts produced
1 undefined read in 12 across 9 entries, with 1 passing test, 0
failing and 0 pending. The counted source keeps the read and its
uses intact. Removing only the instrument's inserted bytes restored
the base under cmp, SHA-256
`1498dfa779e79c2061f6b8c9908e245622765dcbec0cf5daf1a939dfe632d0de`.

The sandbox's one failure was
`unittests:: Public APIs for typescript.d.ts should be acknowledged
when they change`
on both the counted and uninstrumented trees. The latter ran in
32.108 s with 0 passing and 1 failing. The two baseline.diff files
match (cmp exit 0), SHA-256
`a7f7f6228e40a1ff8ccf124454ed6c81c96880beab43a363cc91f00b7d259685`.
This failure predates the head.

Compiler made the count a condition of her acceptance at placement
(11:48:49Z) and gave the go at 12:26:29Z. The gate map's adaptation
`thenIf` asks for `value-count-reached` only if `stock-js-identical` is
false. This head emits identical stock JavaScript, so the count is
evidence for Compiler's acceptance.

## Pins and scope

The owner route is createTypeChecker, getExpandedParameters, then
getUniqAssociatedNamesFromTupleType. The planner pins its whole text,
including the callback, loop bound, later writer and return. It pins
all map and getTupleElementLabel declarations, the binding-label
helper including both recursions and the fallback, and tryAddToSet.
It refuses changed pins, an already adapted owner, LF among CRLF
and bare CR before writing. It checks all six input files again before
writing checker.ts and preserves the existing line endings.

Compiler's 16:54:09Z rule, applied here at 18:59:22Z on #bbssdcy, pins
the ordered checker imports, the barrel, both configs, package.json,
and core.ts's map and tryAddToSet. Every module specifier on the path
must be relative. The planner walks from the owner to the module scope
and refuses another declaration of map, tryAddToSet, getTupleElementLabel
or getTupleElementLabelFromBindingElement. The new rows are
`shadow map in getExpandedParameters refuses` and
`barrel map redirection refuses`.

The barrel's other starred modules are outside the planner's pins.
An extra map export from one of them makes the barrel ambiguous.
Stock tsc reports TS2308 there. Seats runs the type-only tier's gate 2
as a Loom job for this landing, comparing stock tsc diagnostics against
the base over src/compiler. The go/command/steward/gates recipes omit that check.

The other four indexed uses and both set calls keep their bytes.
No producer or published declaration is edited. One refusal-scan
site is in scope and zero lowering-phase sites. Owed are both unit
censuses, the site census, stock-js-identical, declarations-identical,
the wrong-version job, the whole lane and the every-head gates.
