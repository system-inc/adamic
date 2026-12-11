# Shared empty sorted diagnostics

At main 6929ed40, families 203 and 207 are the outer and inner casts
of one result at src/compiler/program.ts:3305:116, sites 12 and 15.
The directory census reported these refusals:

- a cast the runtime can't check: a cast from any to
  SortedReadonlyArray<Diagnostic>, where any has no type to check
- a cast the runtime can't check: a cast from never[] to any, where any
  has no type to check

Adamic's #bbssdcy item 6 (Nov 29, 2026 14:38:57Z) chose a typed shared
constant because an empty array is sorted. Compiler placed it on
#kbcj5nr at 14:39:37Z with Correctness reading and Compiler accepting
on a count of zero identity readers. The mint uses documentation/rulings.md:33
(Nov 5, 2026), with :34 (Oct 7, 2026) reconciled by Adamic's Nov 23
16:19:08Z amendment on #z1qkw7d. The mint is reported in .ts and refused
in .a. The shared array follows Adamic's #r11wppy Nov 17 readonly ruling.

The stock checker found zero comparisons with emptyArray and zero
writes on all followed paths. The only unresolved handle was
src/testRunner/unittests/programApi.ts:234:9,
`assert.isEmpty(program.getGlobalDiagnostics())`. On #kbcj5nr at
15:41:02Z, Compiler confirmed that Chai's assert.isEmpty checks length,
never identity, and that the test runner is outside the tree Adamic
compiles. Compiler accepted zero and directed the lane to build.

The bare annotated literal fails with TS2741 for the missing brand.
Stock TypeScript 6.0.3 accepts the typed literal minted with
`[] as unknown as SortedReadonlyArray<never>`. Both placement probes
had one erased, unchecked mint and matched Node on both backends.
Module-end placement gives all programs one shared array and preserves
every original line number.

The adapter appends the private constant emptySortedArray and makes
the empty-root arm return it. JavaScript gains one fresh array and
that arm's return changes identity. When root names are present and
the checker reports no diagnostics, the other arm still returns
emptyArray. Program's public method returns readonly diagnostics.
Comparisons with the internal emptyArray or writes through a readonly
result are outside that public contract.

The adapter pins the createProgram implementation, the local getter,
its return, condition and arms by AST and text. It refuses drift and
mixed states before writing. An exact applied state is a no-op.
adapter-table-mentions does not apply because no table is involved.

The restoring and fresh-per-call wrong versions fail site-text first.
Fresh-per-call also breaks output-after's same-object-on-repeat check.
The drift version fails refuse-inner-target. Those versions travel as
patches for the build machines. Proved on Loom at main 2da646c5
(#kbcj5nr): the unit census in two passes, 0 newly stopping (J-df8daf5,
J-tsag7b6); the site census, the two casts cleared and 0 new
(J-2xkbsnw, J-9ae7kt1), with wrong-restore-12 putting both back
(J-xtye778); declarations-identical (J-4s5tc91); the whole lane as
head and control, equal bundles (J-evfwsah, J-xt539dz); test.cjs on
an applied tree, 10 rows (J-gahzprt); the three wrong versions red at
their rows (J-wcskd30); and the every-head gates. stock-js-identical
is false by design, and the test.cjs rows are the fixture held to
Node.
