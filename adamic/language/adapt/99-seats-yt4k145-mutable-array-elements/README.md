# Build narrowed arrays where they are owned

Engine 4 counted 15 assert-mutable-array-elements sites in 12 families,
with six first-stop units (#yt4k145). This adapter takes road (c) at three
sites. A kind predicate in the loop's own test narrows each element pushed
(rulings.md:260). Locations below are in the applied tree at a1ff6640.

| Row | Site                             | Road and result                           |
| --- | -------------------------------- | ----------------------------------------- |
| 1   | builder.ts:544:66                | stock trial: (b) TS2352, TS2394           |
| 2   | builder.ts:550:66                | stock trial: (b) TS2352 in the same trial |
| 3   | builder.ts:553:65                | stock trial: (b) TS2352 in the same trial |
| 4   | checker.ts:9481:33               | (c) build exports                         |
| 5   | checker.ts:9495:35               | (c) build reexports                       |
| 6   | checker.ts:9946:40               | probe 4: (b) checked element view waits   |
| 7   | checker.ts:9947:45               | probe 4: (b) checked element view waits   |
| 8   | checker.ts:10364:21              | probe 4: (b) checked element view waits   |
| 9   | parser.ts:10643:21               | probe 4: (b) checked element view waits   |
| 10  | parser.ts:10619:25               | probe 4: (b) checked element view waits   |
| 11  | utilities.ts:643:12              | stock trial: (b) stock TS4104 and TS2352  |
| 12  | checker.ts:10244:133             | probe 3: (a) enum-literal at map argument |
| 13  | checker.ts:18232:27              | probe 1: (a) filter overload 1 refusal    |
| 14  | transformers/utilities.ts:600:12 | (c) build properties                      |
| 15  | commandLineParser.ts:3251:32     | source reading: (b) unchecked downcast    |

The stand-alone probes measured narrowing filter overloads 1 and 3
refused and the readonly element view NotYet. The guarded loop agreed
on Node and both plain backends. Probe 3 stops at 77:49, assigning an
unproven value to an enum member slot Kind.Sub. This is a stand-alone
measurement. The concrete stop at row 12 remains unverified.
The stock readonly trials
for rows 1 and 11 rule out changing the result where its caller expects
a mutable array. Probe 4 measures a readonly element downcast on a
stand-alone shape. The site readings identify where that road is needed.
The chain and pragma arrays are owned elsewhere.
Signature serialization would need a new check at its owner, and the
config array at row 15 can contain unchecked values. Row 10 is one
first stop and row 15 is two. The named measurements are in the audit's
road transcript and stock readonly diagnostics.

This changes JavaScript. Each result is fresh even where filter returned
its argument because every element passed. Adamic accepts that identity
change under Compiler's split. All three scans capture the length once
and fetch each entry by index. Row 14 inlines the existing checks in
order, with one kind test per member.

The public prefix-index row in test.cjs reproduces public-prefix-read.cjs:
stock re-reads index zero when slice copies the accepted prefix, while
road (c) reads it once. Adamic's Nov 23 rule takes the public .d.ts as the
contract. Installing an index getter on a readonly NodeArray is outside
that contract. The public kind-getter and custom-iterator rows preserve
stock's field initializer and read counts.

Two more public test rows show differences under Adamic's Nov 23 rule:

- A transformer hands the factory its own member array. A getter on the
  first node's readonly data property `kind` appends a member during the
  scan. Stock returns the grown array and emits six initializers. The
  captured-length scan emits five.
- A transformer hands the factory an Array subclass with an overridden
  `slice` where the declaration takes `readonly ClassElement[]`. Stock
  calls the override when a member fails the predicate. The
  adapted scan skips that call and emits the same JavaScript.

The preceding 99-correctness-get-properties adapter fixes the owner
that this adapter consumes. Its snapshots precede these edits.

The adapter pins the AST owner, declaration, cast, call and callback at
each site. It resolves the filter import to core.ts before writing and
rejects shadowing and alternate barrel exports, along with
drift, duplicates, and mixed before/after input
before writing. Replay of the complete output writes nothing. The
adapter-table-mentions gate has no declared tsc table to track here.

The target check runs before writing on surviving calls and fails closed
on a two-barrel chain outside the four virtual roots or a namespace merge
in `core.ts`.

The test reads this adapter's own before and after references. The
two-sites, dropped-condition and reversed wrong versions first fail
the exact after spelling for rows 14, 4 and 5. The unchecked-body wrong
version fails refusal (f). The iterator and second-kind-read versions
first fail the corresponding public transformer rows. Dropping the target
check fails the alternate-barrel planning refusal. Loom owns these jobs,
the whole lane, stock
JavaScript and published declaration gates, value counting, and the
unit- and site-level census.
