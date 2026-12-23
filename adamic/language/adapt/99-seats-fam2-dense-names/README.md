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
and bare CR before writing. It checks every file it read again before
writing checker.ts and preserves the existing line endings.

The planner pins the ordered checker imports and, in core.ts, map and
tryAddToSet. It walks from the owner to the module scope and refuses
another declaration of map, tryAddToSet, getTupleElementLabel or
getTupleElementLabelFromBindingElement. It pins no file whole.

## Binding guard

barrel-bindings.cjs holds map and tryAddToSet to core.ts, and the
index declarations adapter reads it for its own three names (#g3cpqk3,
Compiler's rule). checker.ts imports each name from the barrel under
that name, once. TypeScript's resolver, under the compiler's config,
takes both hops to the expected files, and the barrel stars each file
exactly once. Module specifiers in checker.ts and the barrel are
relative, and no star in the barrel reaches outside src/.

Across all of src/, nothing else can supply a watched name: no other
exported declaration of it, no export list or `* as` under it, and no
declaration of it inside a `declare module` or `declare global` body,
which changes what a name means without an export word. Names are
compared as parsed, so an escape or a quoted name can't hide one. A
local of the same name that no module exports is left alone.

Counting every use, as 99-seats-51804mx-tracker-generic-context does for
its one rare name, can't hold here: map appears about a thousand times.

The other four indexed uses and both set calls keep their bytes.
No producer or published declaration is edited. One refusal-scan
site is in scope and zero lowering-phase sites. test.mutants.md plants
the dropped augmentation check.
