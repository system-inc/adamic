# Builder state queries as writable optional function-typed properties

TypeScript v6.0.3, 050880ce59e30b356b686bd3144efe24f875ebc8. Task #qztbxgg, refusal family 11. Type-only: the emitted
JavaScript doesn't change, and both members are `@internal`, so typescript.d.ts doesn't move.

## Why

Family 11 is "a method read as a value (<name> would lose its object, and this with it)". Two of its sites are in
builder.ts's `createBuilderProgram`, at 1715:5 and 1724:5 in the adapted tree (1686:5 and 1695:5 upstream):

- `newProgram.getBuildInfo = () => getBuildInfo(toBuilderProgramStateWithDefinedProgram(state));`
- `builderProgram.hasChangedEmitSignature = () => !!state.hasChangedEmitSignature;`

Each writes a function into a slot declared as a method signature, and methodValueRefusal (internal/lower/refusals.go)
holds such a write, because a method slot can't be proven to hold a this-free function. What tsc means by these members
is a function held in a field: it fills each one with an arrow after the object is built, and reads it back with `?.()`.
So each becomes what it is used as, a property of the same function type, the road 99-method-value-properties took for
32 other `@internal` method signatures. The write is then a field write.

## The edit

Two members in two files, each a method signature marked `/** @internal */` inside a public interface:

| Member | Declaration | Before | After |
|---|---|---|---|
| `Program.getBuildInfo` | src/compiler/types.ts:4934:22 | `getBuildInfo?(): BuildInfo;` | `getBuildInfo?: () => BuildInfo;` |
| `BuilderProgram.hasChangedEmitSignature` | src/compiler/builderPublic.ts:50:5 | `hasChangedEmitSignature?(): boolean;` | `hasChangedEmitSignature?: () => boolean;` |

The member's `/** @internal */` comment is outside the edited span and stays. `Program` merges (types.ts declares it twice),
so the member is found in the one declaration of it that holds the member.

**Writable and optional, unlike the model.** 99-method-value-properties makes its members readonly, because the tree
never writes them. These two are written after their object is built, at the two sites above, so readonly would refuse
the write (stock tsc says TS2540): they stay writable. They stay optional because tsc builds both objects without them
and reads them only through `?.()`. `createProgram`'s program has no `getBuildInfo` until `createBuilderProgram` assigns
it, and program.ts:2628 reads it as `program.getBuildInfo?.()`. `createRedirectedBuilderProgram`'s object literal leaves
`hasChangedEmitSignature` out, `createBuilderProgramUsingIncrementalBuildInfo` gives it `returnFalse`, and
tsbuildPublic.ts:1100 and 1144 read it as `program.hasChangedEmitSignature?.()`.

owners.json pins each member whole, before and after, with SHA-256, by the member node's kind and text, never by a
whole-file digest. The adapter refuses before writing anything on drift, a missing or duplicate member, a member that is
no longer optional or carries a modifier, a half-adapted tree, a bare CR or mixed line endings. A second run writes
nothing.

## Mutant

`node mutant.cjs TREE` runs the adapter in reverse over an adapted tree and restores both members to the optional method
signatures upstream declares, byte for byte, so the tree it leaves is the one where both writes are family 11's.

## Premises a reader can re-check

- **Both members are `@internal`.** Upstream marks each with `/** @internal */` on the member itself, so stripInternal
  drops it and no public declaration moves; `Program` and `BuilderProgram` themselves stay public and unchanged.
- **No other adapter edits these members.** No adapter's code or pins name either declaration's text or either
  assignment, so this one pins the upstream text, and since it pins only the two member nodes, edits other adapters make
  elsewhere in types.ts and builderPublic.ts don't move it.
- **No implementation reads `this`.** Both writes are arrows, and the one other value is `returnFalse` (core.ts), a
  function declaration whose body is `return false`.
- **No variance changes.** Both signatures take no parameters, so a function-typed property and a method signature check
  the same under `strictFunctionTypes`.
- **No other declaration of either member.** `hasChangedEmitSignature` is declared once across src/. `getBuildInfo` is
  also a member of CompilerHost (types.ts:8206), EmitHost (types.ts:8617) and ReadBuildProgramHost (watchPublic.ts:104),
  none of which `Program` extends or merges with, and they stay methods. So no method of either name meets the property
  through a merge or an extension.

See [PROOF.md](PROOF.md) for what was measured.
