# Builder state queries as writable optional function-typed properties

TypeScript v6.0.3, 050880ce59e30b356b686bd3144efe24f875ebc8. Task #qztbxgg, refusal family 11. Type-only: the emitted
JavaScript doesn't change, and both members are `@internal`, so typescript.d.ts doesn't move.

## Why

Family 11 is "a method read as a value (<name> would lose its object, and this with it)". Two of its sites are in
builder.ts's `createBuilderProgram`, at 1715:5 and 1724:5 in the adapted tree (1686:5 and 1695:5 upstream):

- `newProgram.getBuildInfo = () => getBuildInfo(toBuilderProgramStateWithDefinedProgram(state));`
- `builderProgram.hasChangedEmitSignature = () => !!state.hasChangedEmitSignature;`

Each writes a function into a slot declared as a method signature, and methodValueRefusal (go/compiler/lower/refusals.go)
holds such a write, because a method slot can't be proven to hold a this-free function. What tsc means by these members
is a function held in a field: it fills each one with an arrow after the object is built, and reads it back with `?.()`.
So each becomes what it is used as, a property of the same function type, the road 99-method-value-properties took for
32 other `@internal` method signatures. The write is then a field write.

## The edit

Two members in two files, each a method signature marked `/** @internal */` inside a public interface:

| Member                                   | Declaration                        | Before                                 | After                                      |
| ---------------------------------------- | ---------------------------------- | -------------------------------------- | ------------------------------------------ |
| `Program.getBuildInfo`                   | src/compiler/types.ts:4934:22      | `getBuildInfo?(): BuildInfo;`          | `getBuildInfo?: () => BuildInfo;`          |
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

## Test

`node test.cjs TREE` runs on a tree adamic/language/apply.sh wrote and reads only this adapter's own snapshots,
`refs/stage3/99-cli-builder-state-query-fields-before` and `-after`, never the final tree, since a later adapter may
edit the same files. It prints one PASS or FAIL line per row and exits 1 on any FAIL:

- **before members:** both are optional method signatures with no modifier, no parameters and their upstream return
  type, `BuildInfo` and `boolean`, in exactly the upstream text.
- **after members:** both are optional property signatures with no `readonly` or other modifier, typed
  `() => BuildInfo` and `() => boolean`, in exactly the pinned text.
- **only these members replaced:** each -after file is its -before file with the one member's span replaced.
- **builder.ts writes unchanged:** builder.ts is byte-identical across the two snapshots, and createBuilderProgram's two
  writes are found once each, with the same text.
- **whole-file JavaScript identical:** transpileModule (ES2022, CommonJS, LF) gives byte-identical JavaScript for
  types.ts, builderPublic.ts and builder.ts before and after.
- **adapter reproduces -after:** the adapter planned over the -before files writes exactly the -after files.
- **replay:** planned over the -after files, it edits nothing.
- **member drift refused** and **half-adapted tree refused:** a changed member and a tree with one member adapted and
  the other not are refused before anything is written.

The test states the change itself rather than reading owners.json, so an adapter writing anything else goes red.

## Mutant and plants

`node mutant.cjs TREE` runs the adapter in reverse over an adapted tree and restores both members to the optional method
signatures upstream declares, byte for byte, so the tree it leaves is the one where both writes are family 11's. It is
kept beside the plants because it answers a different question: it is the restoring tree for the site census (the two
sites stop again), where the plants show test.cjs catches a wrong output.

Two intentionally wrong versions are kept as unapplied patches against adapt.cjs, each applied with `git apply` before
adamic/language/apply.sh and test.cjs:

- `wrong-readonly.patch` writes `readonly` before each property, the model's form, which stock tsc would refuse at
  both writes (TS2540).
- `wrong-required.patch` drops the `?`, which stock tsc would refuse where the objects are built without the
  members.

Records this page linked were removed from the tree on Dec 9 and are kept in git history before that date.

Each turns the same four rows red, and only them: **after members**, **only these members replaced**, **replay** (the
adapter refuses its own output as carrying a modifier, or as no longer optional) and **half-adapted tree refused** (the
adapter refuses the -after member for the same reason before it reaches the half-adapted check). The other five rows
stay green under both: the plants change no JavaScript and no byte of builder.ts, and a planted adapter reproduces its
own -after.

## Gates

For the self-accept tier for type-only adaptations (Adamic, Nov 29 on #bbssdcy), every gate the adaptation rule owes
green at the cut, each held by:

- **adapter-structural-pins:** owners.json pins the two member nodes by kind and text, never a whole file's digest, and
  test.cjs reads only this adapter's -before and -after refs.
- **ledger-line:** LEDGER.md, added in the same head.
- **adapter-table-mentions:** the adapter relies on no tsc table.
- **stock-js-identical:** test.cjs's whole-file JavaScript row, and Loom's compare of tsc's emit of the adapted files
  against stock.
- **declarations-identical:** both members are `@internal`; Loom's compare of the public .d.ts against stock.
- **adapter-plants-red:** the two wrong patches above, each red on its four rows, with a clean control.
- **unit-census-entry** and **unit-census-directory:** Loom's census of createBuilderProgram's unit, with
  builder.ts:1715:5 and 1724:5 cleared and 0 units newly stopping.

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
