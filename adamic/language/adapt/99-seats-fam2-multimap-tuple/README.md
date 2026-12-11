# Family 2 MultiMap tuple

Compiler placed this site in the self-accept tier on #bbssdcy on
Nov 30, 2026 at 11:48:49Z. The one refusal-scan site is family 2,
`src/compiler/checker.ts:7951:46`, in `mapToTypeNodes` inside
`createNodeBuilder` and `createTypeChecker`. No lowering-phase site
is in scope.

Stock inference presents `MultiMap<__String, [Type, number]>` as
`Map<__String, (number | Type)[][]>`, which can write
`(number | Type)[][]` where `[Type, number][]` is read. The call uses
explicit `<__String, [Type, number]>` arguments so the helper's
value parameter and both bucket paths keep the tuple. The helper's
generic declaration and all public declarations keep their text.

The edit is type-only and stock TypeScript 6.0.3 emits identical
JavaScript. There are no remaining sites in this head's scope.
The full site and unit censuses and the declaration gate are owed
to the build machines.

## Writer and reader paths

The map is fresh at `seenNames`. The call passes it to the helper
and discards the returned bucket. The two writes are the existing
bucket's `values.push(value)` and the missing bucket's
`map.set(key, values = [value])` in `core.ts:1556` and `:1559`.
The existing bucket comes from `map.get(key)`. The other map uses
are guards and a `forEach` that reads buckets. Its callback passes
the bucket to readonly `arrayIsHomogeneous` and iterates the same
tuples to write the separate result array.

The planner pins the owner chain, call statement, binding, guards,
every reference of the map in its owner, and the helper and reader
bodies. It writes only the type argument insertion in checker.ts.
It refuses drift, an extra alias or writer, a second application,
mixed line endings and a bare carriage return before writing.

The plain base probe reproduces the family 2 refusal. The typed
probe exercises the set and push paths, producing a two-entry
bucket. It agrees with Node on the plain backends.
