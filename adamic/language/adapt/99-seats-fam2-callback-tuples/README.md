# Family 2 readonly callback tuples

Compiler routed this type-only head on #bbssdcy on Nov 30, 2026 at
11:48:49Z under the self-accept tier. The rule in
`go/compiler/lower/invariance.go:1886`, at :1917 and :1935, refuses a writable
array element slot when the contextual view can write a value wider than
the slot's own type.

| Family | Applied checker.ts position | Owner                                     | Result |
| ------ | --------------------------- | ----------------------------------------- | ------ |
| 2      | 32670:21                    | discriminateContextualTypeByObjectMembers | Built  |
| 2      | 32694:21                    | discriminateContextualTypeByJSXAttributes | Built  |

Both were refused as a value of type
`(readonly [() => IntrinsicType, __String])[]` seen as
`(readonly [() => Type, __String])[]`, which can write
`readonly [() => Type, __String]` where
`readonly [() => IntrinsicType, __String]` is read.

Each second `map` now explicitly takes
`<Symbol, readonly [() => Type, __String]>`. Its callback continues to
return `[() => undefinedType, s.escapedName] as const`. This gives the fresh
producer its contextual element type at construction. The first map,
the concatenate call, and the callback body keep their text. These are
private call expressions inside `createTypeChecker`. No declaration line
changes and stock TypeScript 6.0.3 emits byte-identical JavaScript.

The stock checker links each map to the overload group in `core.ts:317`.
The producer initializes a fresh array at :324 and pushes one callback
result per iteration at :326. Concatenate may return either array by
identity at :688 or :689, or copy both at :690. The result goes directly
to the readonly `discriminators` parameter at `checker.ts:24964`.
It destructures and reads the tuples at :24967. The separate `include`
array is the one the consumer writes. The mutable concatenate overload
at `core.ts:671` stays. The stock checker compares all 63 direct
concatenate resolutions across the two trees.

The adapter binds the callees through the compiler's namespace barrel
and pins both local owners, the map and concatenate overloads and
implementations, and the reader body by their nodes and exact text. It
writes only checker.ts and refuses a changed path, a repeat application,
mixed line endings or a bare CR. The snapshot test checks each site,
exact replay, and refusal fixtures. The two restoring patches should
fail their respective site rows. The drift patch should fail the
drifted object statement row.

Both base probes reproduce the refusal. Both edited probes agree with
Node on the plain JavaScript and native backends. This evidence covers
two refusal-scan sites and zero lowering stops. Neither site is a
unit's first stop. No candidate site was left out. The full site census
and both unit passes, declaration identity, whole lane, every-head
gates and intentionally wrong runs are owed to the build machines.
