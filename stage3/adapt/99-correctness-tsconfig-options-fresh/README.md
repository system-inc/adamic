# Build convertToTSConfig's compilerOptions as a fresh local

Adamic ruled on #db79g62, Nov 30, under Performance's fixed tag rule: where Reach can't settle an `assign` target, the
bag is built as a fresh local first, where stock creates that object fresh at that point and nothing else holds it.
This covers `convertToTSConfig` at upstream `commandLineParser.ts:2697`, the last of the four `assign` callers that
left `core.ts:1367`'s computed write unsettled. The other three are in `parseConfig`, and 52-json-values' rule 17
carries them.

Stock builds `compilerOptions` as the first property of the `config` literal, then writes the implied options into it
with `assign(config.compilerOptions, ...)`. The adaptation moves that literal one statement up, unchanged except for its
indentation, into `const compilerOptions: CompilerOptions = { ... };`. `config` opens with the shorthand
`compilerOptions,`, and the call becomes `assign(compilerOptions, ...)`. The annotation gives the local the type
`config.compilerOptions` had, `TSConfig`'s `CompilerOptions`, so `assign` infers what it inferred before.

It is JavaScript-changing in text only:

- Evaluation order. The literal was already the first thing `config`'s initializer evaluated, after `watchOptionMap`.
  It is now the statement before, so every read and call runs in the same order.
- Identity. `config.compilerOptions` is the same object the local names, and `assign` writes into that object, as
  stock does. Its only holder before the call is `config`, a local returned after it.
- Key order. `compilerOptions` stays `config`'s first own key, and the bag's own keys are the literal's, in order, then
  the implied ones `assign` appends.
- Keys. The implied options come from the `computedOptions` table, through `serializeOptionBaseObject`, which keeps
  only declared option names.

The adapter pins the whole `convertToTSConfig` declaration by kind, name, before and after text, and SHA-256. The
before text is the owner as the earlier adapters leave it: upstream, with 20-optional-declarations' `watchOptions?:
object | undefined` in `config`'s annotation and 32-indexed-reads-program's three `computedOptions[option]!` reads.
No other adapter edits inside this owner. The directory sorts after both. At load the adapter checks that the after pin
is exactly the hoisted before pin, by the same parse that describes the edit. It refuses drift, a duplicate owner, a
half-adapted owner (the literal hoisted with `assign` still on `config.compilerOptions`), a bare CR and mixed line
endings, before any write. Replay writes nothing. The edit adds no element access, so 32-indexed-reads-program's
file-wide inventory of `commandLineParser.ts` is unchanged.

From the repository root, run:

    NODE_PATH="$PWD/stage3/api/node_modules" node stage3/adapt/99-correctness-tsconfig-options-fresh/test.cjs TREE

The rows:

- `shape: compilerOptions hoisted to a fresh local` checks the after pin's hoist: the annotated local right before
  `config`, `config` opening with the shorthand, and `assign` writing the local.
- Four witness rows load stock tsc 6.0.3's own bundle twice, once as shipped and once with the emitted literal hoisted
  the same way, and compare what `convertToTSConfig` returns for a config parsed with `parseJsonConfigFileContent`:
  `config`'s own key order, the bag's own key order and prototype, and every value. The cases are implied options from
  `module: nodenext`, no implied options, `paths` with watch options, and `existingOptions` carrying `kind`.
- `wrong version literal not hoisted` passes only when that version, the literal left inline, turns exactly the shape
  row red. An unhoisted literal emits stock's JavaScript, so only the shape row can see it.
- The snapshot rows read the applied tree's before and after snapshots, check them against the pins, apply the adapter
  to the before snapshot, replay it, run each refusal, and compare stock public declaration emit byte for byte.
