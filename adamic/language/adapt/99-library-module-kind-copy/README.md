# Copy the printer's module kind options

Adamic, task #w743639 (J in reverse), road (b) ruled on Nov 29, 2026.

`createPrinter` passes fixed `PrinterOptions` to a helper that reads a
record typed `Pick<CompilerOptions, "module" | "target">`. Copy the fields
by arm, using a conditional at the call.

A numeric `module` is read twice, and `target` is skipped on that path.
Otherwise read `module` once and copy `target`. The module worker and the
target worker only read those named fields and do not observe the
object's identity. For data properties the printed values are identical.
The fallback reads `target` once where upstream reads it twice.

The adapter finds exactly one `moduleKind` var in `createPrinter` through
the stock TypeScript 6.0.3 AST. It checks the initializer's exact bytes
and leaves the approved edited spelling intact on reapplication. The
receiver-printer adapter runs before this edit.

## Value identity, line by line

The JavaScript changes at the one call, and nothing else:

- Identity. `getEmitModuleKind` is `_computedOptions.module.computeValue`
  (upstream utilities.ts:9293). It tests `typeof compilerOptions.module`,
  returns that field when it is a number, and otherwise hands the object
  only to `_computedOptions.target.computeValue`, which reads
  `compilerOptions.target` and returns (upstream utilities.ts:9050 to
  :9061). Neither worker stores, compares, enumerates or passes on the
  object, so no code reads the fresh object's identity, and it does not
  outlive the call. createPrinter keeps only the returned kind.
- Absent keys. The numeric arm's copy omits `target`, which the module
  worker never reads once `module` is a number. The fallback arm runs only
  when `module` is not a number, and its copy omits `module`: the worker's
  test then sees `undefined`, also not a number, and the worker never reads
  `module` again on that path. Whatever non-number `module` held, both
  sides take the target path.
- Key order. Each copy has one key, and nothing reached from the call
  spreads, enumerates or serializes it.
- Thrown errors. Printer options built as data properties cannot throw on
  a read. A getter-backed object is outside the data-property contract
  (Adamic's Nov 23 rule); the test's getter rows record that with a
  numeric `module` neither side reads `target`, so a throwing `target` is
  not reached at the call, and on the fallback both sides throw at their
  first `target` read.
- Timing of reads. With a numeric `module`, upstream reads `module` twice
  (the test, then the return) and so does the copy (the test, then the
  copy), and neither reads `target`. On the fallback, upstream reads
  `module` once and `target` twice, once when it is ES3 (utilities.ts:9051);
  the copy reads `module` once and `target` once, and the worker's reads of
  the copy give back that one value. No code between the copy and the
  worker writes either field, so for data properties each read gives the
  value upstream's would. This is the one difference the ledger names.
- Where the kind shows. The printer reads `moduleKind` once, in
  emitHelpers on a Bundle, where `ModuleKind.None` skips the bundle's
  helpers (upstream emitter.ts:2051). The fallback never returns None, so a
  swapped arm shows only on a Bundle printed with module None; the value
  rows include those.

## Test

`NODE_PATH="$PWD/adamic/language/api/node_modules" node adamic/language/adapt/99-library-module-kind-copy/test.cjs TREE`
on a tree `adamic/language/apply.sh` wrote. It reads only the adapter's own
`-before` and `-after` refs. First it checks the adapter: the refs differ
in emitter.ts alone, the first application to `-before` writes `-after`
byte for byte, a replay writes nothing, and five drifted inputs are refused
whole. Then it compiles both snapshots' src/compiler with stock TypeScript
6.0.3 and runs 90 value rows on each: the lane's 42, module absent,
CommonJS, ES2015, ES2022, ESNext, Node16 and Preserve crossed with target
absent, ES5, ES2015, ES2020, ES2022 and ESNext, through
`createPrinter(...).printFile(...)`; and the same crossing with
`ModuleKind.None` added, 48 rows, through `printBundle` on two files whose
second carries an unscoped helper, the one output the kind reaches. The
rows run again on builds where the same wrapper sits around the changed
call on both sides. Their output must be unchanged, and the call must be
reached once per row on both sides, returning the same kind row by row.
The getter rows record the fallback's single `target` read as the named
difference, and a throwing `target` with a numeric `module` unread on
both. Last, it reads the moduleKind statement from both snapshots by node.
