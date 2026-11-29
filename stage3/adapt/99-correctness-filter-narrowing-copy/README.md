# Copy mutable narrowing filter results

This JavaScript-changing adaptation implements road C of #ev14ch9. The original
mutable narrowing overloads can return a caller's writable T[] typed as U[].
The two internal helpers build fresh arrays and push only elements the
predicate narrows to U. The optional helper returns undefined for undefined
input. An all-pass or empty input now produces a new array.

Each pin covers one function, the filter declaration group, or one import.
The existing adapters retain ownership of getConfigFileSpecs,
transformTypeScript, symbolTableToDeclarationStatements and the checker and
services namespace imports. The mutable narrowing signatures are removed.
The other six signatures and the filter implementation retain their text.

Run `node test.cjs TREE` on a stage3 apply tree to replay this adapter's
snapshots and exercise the helpers. The test
`freshResultWhenEveryElementPasses` catches a helper that returns its argument
when all elements pass.

In the full-mode census, convertToJson reaches filterNarrowed through
convertArrayLiteralExpressionToJson. Its next prerequisite on this path is
lowering the predicate call `f(value)` when the target includes
`AdamicJsonRecoveryObject`. The lowerer currently requires a named required
field to check on the target's base. The JSON conversion unit was already
blocked at the original filter overload.
