# Construct each syntactic result member

## Premises

The preceding `99-seats-scout24-syntactic-result-member` adaptation records
`reportFallback: true` on the member with a `TypeNode`. The two members
with an undefined type carry `true` and `false`, respectively. The old
implementation makes one object with independent union-typed fields and
asserts it as `SyntacticResult`. Adamic reports an unchecked cast at
`expressionToTypeNode.ts:167:12`.

The one-argument overload defaults the flag to true for either a node or
undefined. The two-argument overload requires an undefined type and
passes its flag through. The implementation signature also allows a
node and false. No overload admits that call, and the helper is
file-local. The node branch would return that node with a true flag,
which is the flag its member declares.

## Edit and escapes

The adapter finds the private alias and overload group by their
top-level declarations using stock TypeScript 6.0.3. It checks the union,
both overloads, and the before or after implementation before editing.
The implementation explicitly returns `SyntacticResult`, with a fresh
object for each branch and literal values for its flag. The adapter
preserves the source line endings and a second run writes nothing.

Each overload still returns a fresh object with the same two own keys in
the same order, the same node or undefined, and the same flag. The node
escapes by its original identity. The preceding adapter pins the local
constructors and result uses, including the seven flag readers. Each
reader observes a flag only after the result type is known to be
undefined. The result alias and overloads are private, so the edit
requires no public API sanction.

## Checks and restoring mutant

Apply the stack on main and on the branch into separate directories.
Run stock TypeScript 6.0.3 with `tsc -b src --pretty false` from each tree
using the upstream lockfile dependencies. Bundle each
`built/local/typescript/typescript.d.ts` with upstream's
`scripts/dtsBundler.mjs` and compare the resulting `typescript.d.ts` files
using `cmp`.

Run `go test ./internal/oracle -run '^TestSyntacticResultMembers$' -count=1 -v`.
The construction pin compares Node, the native backend and the JavaScript
backend on the full set of overload paths. The adjacent cast pin checks
the position and words of the refusal. To restore the old implementation
in the positive pin, copy `cast.ts` over `construct.ts` in a scratch checkout
and run the same test with `-run '^TestSyntacticResultMembers$/^construct$'`.
The lowering check must fail at the restored return cast. In the adapted
compiler tree, the restoring edit is the reverse diff between this
adapter's before and after snapshots. Scan the
`expressionToTypeNode.ts` import closure with the stage 3 scan-all probe
to compare the cast stop across those states.
