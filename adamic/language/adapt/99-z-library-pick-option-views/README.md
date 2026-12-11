# Library option copies

For #w743639, apply Adamic's Nov 29 road C and add-truth rulings at the
three family 16 call sites. The copies snapshot the fields that the
callees read. Their eager, once-only reads are recorded in the ledger.
Getter-backed options are outside the data-property contract.

The three optional property unions allow the copies to pass present
undefined under exactOptionalPropertyTypes. The adapter runs after
99-method-value-views because that adapter matches complete owner bodies
in emitter.ts and tsbuildPublic.ts. The two later adapters touch other
owners.

## Value identity, line by line

The JavaScript changes at the three calls, and nothing else:

- Identity. createWatchFactory reads `options.extendedDiagnostics` and
  `options.diagnostics` in its first statement and never passes on,
  stores, compares or enumerates `options` (upstream watch.ts:745 to
  :751). printSourceFileOrBundle's `mapOptions` reaches
  shouldEmitSourceMaps, getSourceRoot, getSourceMapDirectory,
  getSourceMappingURL and createSourceMapGenerator, each of which reads
  fields by name; the generator reads `extendedDiagnostics` once and keeps
  nothing of the object (upstream sourcemap.ts:36 and :40). No code reads
  the fresh objects' identity, and neither outlives its call.
- Key order. Nothing reached from the three calls spreads, enumerates or
  serializes either object, so the copies' key order is unobservable.
- Thrown errors. tsc builds CompilerOptions and BuildOptions as data
  properties, whose reads cannot throw. A getter-backed object is outside
  the data-property contract (Adamic's Nov 23 rule); the test's getter
  rows record that a throwing getter throws from the copy at the call.
- Timing of reads. Each copy reads its fields eagerly, once each and in
  literal order, at the call. Upstream reads them conditionally: the
  watch fields only with a truthy `host.trace`, `diagnostics` only when
  `extendedDiagnostics` is falsy; the emitter fields as the output's kind
  and file name decide, `inlineSourceMap` and `sourceRoot` up to twice
  each and `mapRoot` up to four times. No code in src/compiler writes any of these
  fields, so for data properties each read gives the value upstream's
  read would give. This is the one difference the ledger names.

## Test

`NODE_PATH="$PWD/adamic/language/api/node_modules" node adamic/language/adapt/99-z-library-pick-option-views/test.cjs TREE`
on a tree `adamic/language/apply.sh` wrote. It reads only the adapter's own
`-before` and `-after` refs. First it checks the adapter: the refs differ
in the four files alone, the first application to `-before` writes `-after`
byte for byte, a replay writes nothing, and six drifted inputs are refused
whole. Then it compiles both snapshots' src/compiler with stock TypeScript
6.0.3 and runs the 47 value rows of the lane's scalar witness on each: both
watch copies under trace off and on, with each flag absent, false or true;
each emitter field absent and present; and a JSON file. A directory
watcher's elapsed milliseconds are normalized, since they are time rather
than a value. The rows run again on builds where the same wrapper sits
around each changed call on both sides. Their output must be unchanged,
and each call must be reached, as often on `-after` as on `-before`. The
getter rows record the eager reads, and a throwing getter's error, as the
named difference. Last, it reads each call's whole text and the three
property signatures from both snapshots by node.
