# Initialize EmitNode's required fields

Correctness, engine 1 shape 3, #db79g62 and #dedemfs. The new records at
`factory/emitNode.ts:43` and `:50` and the fresh destination at
`factory/nodeFactory.ts:7531` have three own keys from birth. The values are
`flags: 0`, `internalFlags: 0` and `autoGenerate: undefined`. The source-file
branch still writes `annotatedNodes: [node]`. This is JavaScript-changing.

The reader audit on 2da646c5 scanned 714 adapted source files, including the
harness and test runner. It recorded 113 receiver field accesses (42 write-only),
12 named binding reads, 129 other EmitNode expressions, 246 symbol hits, and
27 enclosing-object candidates. It found zero observers of the new own keys
and zero reads that distinguish the changed numeric values.

| Class              | Audited readers, under `src/compiler` unless noted                                                                                                                                                                                                                    |
| ------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| (i) Defaults       | `utilities.ts:1366` and `:1376` fall back with `\|\| 0`. `emitter.ts:6273` falls back with `\|\| EmitFlags.None`.                                                                                                                                                     |
| (i) Bitwise reads  | `factory/emitNode.ts:53`, `:83`, `:104`, `:125`, `:335`; `factory/emitHelpers.ts:425` and `:518`. Bitwise conversion treats undefined and zero alike.                                                                                                                 |
| (iii) Value tests  | `utilitiesPublic.ts:1604` and `:1609` test `autoGenerate !== undefined`. Both record layouts give undefined until a generated identifier's metadata is written.                                                                                                       |
| (iv) Named copy    | `factory/nodeFactory.ts:7507` calls the merge. Its `if (flags)` and `if (internalFlags)` at `:7537` and `:7542` skip undefined and zero. Existing destinations receive the same writes. The immutable mask stays in place, and the merge never copies `autoGenerate`. |
| (iv) Serialization | `src/harness/harnessUtils.ts:169` serializes the outer AST. Its switch at `:200` skips `emitNode`.                                                                                                                                                                    |

The statement that `getOrCreateEmitNode` “writes `{}`” is now out of date in
`99-truthful-generated-name-emit-node/README.md:21` and
`99-truthful-generated-name-emit-node/adapt.cjs:9`.

The three keys now exist from birth, so they come first in an EmitNode's own
key order. That is observable only where something enumerates an EmitNode,
and nothing does. The same compiler API audit over the 714 adapted files,
src/harness and src/testRunner included, finds no spread of an EmitNode, no
`Object.keys`, `entries`, `values` or `assign` over one, no `for...in` over
one and no `JSON.stringify` of one. The enumerations it does find walk a Node,
never an EmitNode's keys: `cloneNode` (nodeFactory.ts:6480) and the source
file copy (nodeFactory.ts:6218) copy `emitNode` as one reference, and the
harness serializer (harnessUtils.ts:113, :169 and :188, and jsDocParsing.ts:101
through it) skips the `emitNode` key. Compiler accepted on this statement
(#dedemfs, Nov 29).

The adapter identifies each allocation by AST kind and exact spelling, then
checks the complete before and after owner declarations and their SHA-256
pins. Both files must agree on the phase. It verifies both before any edit and
replay writes nothing. The duplicate-allocation test reaches the AST site
guard before the whole-owner drift check. The line-ending guard refuses bare
CR and mixed line endings. It allows the exact single LF that the generated-name
adapter inserts in nodeFactory's CRLF import list and preserves it in the output.

Install the pinned build dependencies before running the witness. The test
links `adamic/language/typescript/node_modules` into each scratch compiler tree. Run
from the repository root against a fully applied tree with `adamic/language/api` already installed.

```sh
(cd adamic/language/typescript && npm ci --ignore-scripts --no-audit --no-fund)
NODE_PATH="$PWD/adamic/language/api/node_modules" node adamic/language/adapt/99-z-correctness-emit-node-fields/test.cjs APPLIED_TREE NEW_EVIDENCE_DIR
```

The witness reads the adapter's own before and after Git refs, builds each
snapshot with Hereby and checks emitted JavaScript, source maps, declarations,
diagnostics and the stripped declaration output. For the negative control,
append `--mutant` with a separate evidence directory. The ordinary allocation
starts with `EmitFlags.NoComments` and `fixtures/comments.cjs` goes red by
losing the comment on a statement annotated with `setSourceMapRange`. The
full-lane count and oracle are build-machine work.
