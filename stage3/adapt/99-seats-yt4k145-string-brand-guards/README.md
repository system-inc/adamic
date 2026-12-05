# Family 97, remove-string-brand (#yt4k145)

R1 in `serializeSymbolWorker` at `src/compiler/checker.ts:9728:69`
belongs to `createTypeChecker`. This adaptation keeps the escaped spelling's
length. It substitutes a once-called arrow with a `typeof` guard for the cast
and optional length. The tally is read before the alias, the escaped text is
read once if the alias exists, and the final tally is stored last.
JavaScript changes on this statement. No public declaration is edited.

R2 in `createHoistedVariableForPrivateName` at
`src/compiler/transformers/classFields.ts:2972:22` belongs to
`transformClassFields`. Its ruled form keeps the single producer call and
the original node fallback. Both backends stopped on that form with
`stage 0 can't lower ?? whose sides have different types yet`. This adapter
covers R1 only. The R2 witness remains in the audit.

Adamic, Nov 29 2026 22:23:07Z, #bbssdcy:

> 2. **97: yes to both**, on the same rule, with the Node witnesses as
>    conditions: the length keeps the escaped spelling, and the prefix keeps the
>    original node fallback. A malformed non-string input is outside the
>    contract, since both inputs are typed `string` by tsc's own declarations.
>    Pin the two witnesses, and name the non-string row as outside. The 63
>    bare-`string` casts are a separate scout, counted by first stop before any
>    lane builds.

Adamic, Nov 23 2026 03:52:11Z, #bbssdcy:

> The audit is over the program Adamic compiles, tsc's own producers. A caller
> who hands tsc a getter where the `.d.ts` declares a data property, or who
> rewrites an exported internal table, is outside the contract I named on
> family 34: the public `.d.ts` and the behavior tsc's baselines and the
> bundled API test pin. How many times a getter runs, and whether a table tsc
> never writes stays closed, are no promise the declarations make.

The pinned source declares `readonly escapedText: __String;` on
`Identifier` in `src/compiler/types.ts:1702` and on `PrivateIdentifier`
in `src/compiler/types.ts:1802`. The alias is an identifier or undefined
(`src/compiler/checker.ts:9727`). The private-name producer returns
`__String | undefined` (`src/compiler/utilities.ts:2365`). Ruling 37 describes
`__String` as a runtime string with a compile-time-only brand. Its declaration
at `src/compiler/types.ts:6203` includes the branded void arm and
`InternalSymbolName`.

`test.cjs` drives the actual snapshot output beside stock. The escaped
spelling witnesses keep 4 for `__a` and 5 for `___a`, where `idText` would
give 3 and 4. The outside row passes a malformed non-string with length 7.
Stock adds that length. The guard adds zero in its place. Neither version
exposes a new object, touches key order, or changes the order of these reads
on contract inputs.

The adapter finds the expression statement inside `serializeSymbolWorker`
and pins that statement, its trailing comment and the preceding alias
declaration by AST and exact text; the premise reads only the statement.
It refuses drift and mixed line endings in `checker.ts` before writing, and
replay leaves the file untouched.
The output test reads the adapter snapshots, so a later edit to the final
working copy does not alter its input. The wrong versions change the length
to use `idText` or retain the original cast. The restoring version retains
the original cast as a census control.

Adapter-table-mentions: this edit depends on no table declared by tsc.

The historical first stops are `checker.ts:1996:17`, NotYet "an array of any",
and `visitorPublic.ts:623:139`, NotYet "an overloaded function as a value"
(J-n0rphwc at `a1ff6640`). This edit targets a site beyond the first stop.
Compiler accepted it under her delegation (Nov 30 on #yt4k145).

## Value count evidence

value-count-reached accepts "a fixture held to Node that drives it". In
test.cjs, these rows run the stock and adapted statement side by side in
Node, each under a traced context and alias that record every read and
write in order, and they are this head's value count:

- "R1 contract undefined", "R1 contract a", "R1 contract _a",
  "R1 contract __a", "R1 contract ___a" and "R1 contract __a__b": the
  same final tally and the same reads and writes, in the same order, on
  both sides.
- "R1 escaped spelling witness __a" and "R1 escaped spelling witness
  ___a": both sides count the escaped spelling (4 and 5), where `idText`
  would give 3 and 4.

The malformed non-string input is printed as an OUTSIDE line, never a
pass or fail.
