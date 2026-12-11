# Engine 4 assert-dynamic-key

Diagnostics reads this head for #yt4k145. Adamic accepts the JavaScript
change. Seats counted three sites at a1ff6640, each the ordinal 1 first
stop of its enclosing function:

| Seats sites.tsv | Site                 | Unit                   |
| --------------- | -------------------- | ---------------------- |
| 46              | parser.ts:10729:22   | extractPragmas         |
| 47              | parser.ts:10781:18   | addPragmaForMatch      |
| 129             | utilities.ts:9468:62 | getCompilerOptionValue |

The casts were refused under documentation/rulings.md:11. The own-key predicate
uses the checked .ts rule at :149. The strict predicate proves its result
with eight literal equality tests under :147.

The pragma table tsc declares in types.ts:10276 has these nine own keys:
reference, amd-dependency, amd-module, ts-check, ts-nocheck, jsx, jsxfrag,
jsximportsource, jsxruntime. ConcretePragmaSpecs gives their types, and
PragmaPseudoMap maps over those keys. The parser's old check reads the
value and checks its truthiness and kind. An inherited constructor has
no pragma kind. Testing it with in would claim a key outside the type.

StrictOptionName at utilities.ts:9426 is a type alias with no runtime
list. Its members match the eight strictFlag entries in tsc's options:
noImplicitAny, noImplicitThis, strictNullChecks, strictFunctionTypes,
strictBindCallApply, strictPropertyInitialization,
strictBuiltinIteratorReturn, useUnknownInCatchVariables.

Stock tsc accepted Object.prototype.hasOwnProperty.call on the table
with no import or cast. The bare hasProperty form failed because the
parser has no binding. Adding an import in a scratch trial succeeded
with core.ts's adapted generic helper. This adapter uses the direct
own-key test. The earlier argument-count edit keeps the nine keys.

Stock tsc accepted strict forms A, B and C. B preserves strict defaults
and the option reads for outside keys. The strict arm reads option.name
once into a local, preserving descriptor getter order. A skips that
fallback and can return undefined for an unset strict option. C would
widen getStrictOptionValue and emit identical JavaScript. It was
measured only. B leaves getStrictOptionValue itself untouched.

## Observations on the applied base

- parser.ts:10729 and :10781 preserve the pushed entries, argument key
  order, return values and thrown error class, message and input.
  Both paths retain each accepted table value and the caller's range.
- The Proxy traces show a new own-key query before each accepted lookup.
  XML reference (both cases), both amd-module inputs, XML ts-check,
  single-line ts-check, ts-nocheck and jsx, and multi-line jsx retain
  the existing value reads in order after that query.
- XML constructor and single-line constructor previously read the
  inherited value and its kind. The guard performs just the own-key
  query. XML unknown and single-line param also replace the missing
  read with an own-key query. The multi-line JSDoc input queries param,
  then skips the old missing read. Multi-line `__proto__` also skips the
  inherited value and kind reads. See every trace in test.cjs output.
  These reads differ for source comments, but the ordinary tsc table
  produces the same parser result. The additional Proxy hook and any
  effects of replacing the internal table are outside its normal use.
- utilities.ts:9468 preserves return values, error observations and the
  exact options read order, including the strict defaults of notStrict
  and the allowJs and plain arms. The plain types option retains the
  returned array identity.

A strict constructor lookup reaches this helper only from outside tsc's
own option tables, outside the contract under Adamic's Nov 23 rule.
Stock and adapted code return true in Node on that input, while Adamic's
backends stop loudly with exit 70 under documentation/rulings.md:309.

All base mentions of commentPragmas under src/:

- compiler/parser.ts:43 imports the table.
- compiler/parser.ts:10717 explains the argument regex mutation boundary.
- compiler/parser.ts:10730 and :10782 fetch the candidate pragma.
- compiler/types.ts:10276 declares the table.
- services/classifier.ts:14 imports it for classification.
- services/classifier.ts:941 discusses matching the pragma syntax.
- services/classifier.ts:945 tests membership for classification.

The adapter leaves the table and the values fetched from it unchanged.
It pins the parser name statements and following reads, the import, the
table's ordered keys, the strict alias and helper, and the options return.
It refuses text drift, a changed key set and partial application before
writing. A replay performs zero writes. The whole-file name screen
rejects any other identifier spelled isCommentPragmaName in parser.ts
or isStrictOptionName in utilities.ts, in every lexical scope. Replay
allows those names only at the pinned declarations and call positions.
The stock TypeScript checker checks every identifier in the edits on the
adapter's archived after snapshot. It resolves each binding, including
property names, against the intended declaration. It follows existing
imports only when their named specifiers retain their before positions
and text. Globals must resolve directly to default library declarations.
The inserted undefined compares by symbol identity to a bare read in a
scratch module in the same program. Object import and local undefined
fixtures exercise both refusals. The emitted parser comparison runs
with the compiler modules' actual bindings. The witness also covers a
valid JSX import-source comment and a descriptor
whose name getter returns a different value on its second read.

This adaptation assumes the standard library's intrinsics are unmodified.
The checker proves declarations. No check of names can prove an
intrinsic's value at run time. Under Adamic's Nov 23 rule, a caller who
rewrites `Object.prototype.hasOwnProperty` is outside tsc's contract.
The pinned source never writes `Object.prototype`. Review-w read 25's
probe, `runtime-object-write.patch`, is the witness kept with the head's
review on #yt4k145.

The wrong-in-test, wrong-guard-inverted and wrong-strict-outside patches
are expected to fail after-text comparisons. The predicate rows also
detect the inherited key, and the paired observations detect the
inverted guard and the lost outside default. The wrong-strict-name-dropped
patch fails the alias membership comparison. The wrong-table-unchecked
patch fails the tenth-key refusal. The wrong-no-name-screen patch fails
the reviewer shadow refusal. The wrong-two-name-reads patch fails the
strict descriptor comparison. The wrong-no-resolution-check patch fails
the reviewer Object import refusal. The patches are for Loom's red jobs.

Loom owes the unit and site censuses, whole lane, declarations-identical,
value-count-reached, the every-head gates and the wrong versions with a
clean control. The shape probe is separate from those censuses.

## Exposed stops

The unit census at 6f38d763 (J-z4hfc93 entry, J-6787mh6 directory) has
0 units newly stopping and getCompilerOptionValue cleared. Two units
moved their first stop to upstream bytes this adapter doesn't write:

- addPragmaForMatch, from Refused parser.ts:10781:18 to NotYet
  parser.ts:10792:20, "a checked view of PragmaDefinition<string,
  string, string, string> over the union ..., whose members no literal
  tag tells apart", the union being the pragma table's argument specs,
  elided here.
- extractPragmas, from Refused parser.ts:10729:22 to NotYet
  parser.ts:10733:22, "a narrowed union member whose object tag cannot
  be checked with typeof; keep differently held object kinds in
  separately typed variables".

Both reasons are on the meter's list, so both are exposures under
Adamic's Nov 22 rule. Optimizer's pragma road A takes them.

## Value count evidence

value-count-reached accepts "a fixture held to Node that drives it". In
test.cjs, these rows run stock and adapted code side by side in Node on
each changed path, and they are this head's value count:

- extractPragmas: "triple slash results, key order and errors (7)".
- addPragmaForMatch: "single line results, key order and errors (5)",
  "multi line results, key order and errors (4)", "jsxImportSource
  preact on both sides", and "emitted compiler preserves jsxImportSource
  preact on both sides".
- getCompilerOptionValue: "strict descriptor reads and result", the
  nine "strict option <name> (9 combinations, identical reads)" rows,
  "constructor strict lookup (Node true on both sides, ruled backend
  stop in probe)", and "allowJs and plain option (identical reads)".
