# Copy convertToTSConfig's compilerOptions into a fresh {}

Adamic ruled on #db79g62, Nov 30, under Performance's fixed tag rule: where Reach can't settle an `assign` target, the
write goes to a fresh object, where stock creates the old one fresh at that point and nothing else holds it. This
covers `convertToTSConfig` at upstream `commandLineParser.ts:2697`, the last of the four `assign` callers that left
`core.ts:1367`'s computed write unsettled. The other three are in `parseConfig`, and 52-json-values' rule 17 carries
them.

Stock builds `compilerOptions` as the first property of the `config` literal, then writes the implied options into it
with `assign(config.compilerOptions, ...)`. The `config` literal stays exactly as stock has it. Only the call changes,
to four statements:

    const compilerOptions: CompilerOptions = {};
    assign(compilerOptions, config.compilerOptions);
    assign(compilerOptions, optionMapToObject(serializeCompilerOptions(impliedCompilerOptions, pathOptions)));
    config.compilerOptions = compilerOptions;

Two earlier versions didn't hold:

- The first hoisted the literal into `const compilerOptions: CompilerOptions = { ... }` and wrote into that local.
  Performance's trace at that head, J-20sd0xw, settled the other three sites but not this one: reach can't follow the
  `...optionMapToObject(optionMap)` spread inside the hoisted literal, so the target stayed unknown.
- The second wrote `config.compilerOptions = assign<CompilerOptions>({}, config.compilerOptions, optionMapToObject(...))`.
  Stock tsc refused it (J-agwyf0b, `TS2345` at the third argument): `optionMapToObject` returns `object`, which isn't a
  `CompilerOptions`. Stock's own call infers `assign`'s `T` as `object` from both arguments, and the explicit type
  argument broke that.

Now the target of both writes is a const bound to a plain `{}`, which reach settles, and the spread literal is only ever
a source. Neither call takes a type argument. The first infers `CompilerOptions`. The second infers `object` from its
two arguments, exactly as stock's call does, with an annotated `CompilerOptions` target.

It is JavaScript-changing, and value-identical by construction:

- Keys, order and values. The first `assign` walks the literal's own keys in for-in order and copies each one
  `hasProperty` holds for, which includes the ten keys the literal sets to an explicit `undefined` (`showConfig`,
  `configFile`, `configFilePath`, `help`, `init`, `listFiles`, `listEmittedFiles`, `project`, `build`, `version`). The
  second copies the implied options, appending each key the literal doesn't have, exactly as writing into the literal
  appends them. The fresh `{}` ends with the keys, order and values stock's literal ends with, on the same plain
  prototype.
- Holders. `config` is created fresh in this function, and nothing holds its `compilerOptions` before it's returned at
  :2698. Reassigning `config.compilerOptions` writes an existing key, so it keeps its place as `config`'s first own key.
- Reads and order. `config.compilerOptions` is read, then the implied options are serialized, as stock's one call
  evaluates its arguments. The copy reads each of the literal's values once more. They are plain data properties of a
  literal this function just built.
- Names. No local or parameter of `convertToTSConfig` is named `compilerOptions`. In the owner the name appears only as
  `config`'s property key and as `config.compilerOptions`.
- Keys copied. The implied options come from the `computedOptions` table, through `serializeOptionBaseObject`, which
  keeps only declared option names.

`TSConfig.compilerOptions` stays writable after every earlier adapter: 99-correctness-axolotl-c widens only
`exclude` and `include`, and nothing else edits the interface.

The adapter pins the whole `convertToTSConfig` declaration by kind, name, before and after text, and SHA-256. The
before text is the owner as the earlier adapters leave it: upstream, with 20-optional-declarations' `watchOptions?:
object | undefined` in `config`'s annotation and 32-indexed-reads-program's three `computedOptions[option]!` reads.
No other adapter edits inside this owner, and the directory sorts after both. At load the adapter checks that the
before pin holds the stock statement once, the after pin holds the four new statements once, neither holds the
other's, and replacing the one with the other in the before pin gives exactly the after pin. It refuses drift, a
duplicate owner, a half-adapted owner (the options copied but `config.compilerOptions` never reassigned), a bare CR and
mixed line endings, before any write. Replay writes nothing. The edit adds no element access, so
32-indexed-reads-program's file-wide inventory of `commandLineParser.ts` is unchanged.

From the repository root, run:

    NODE_PATH="$PWD/adamic/language/api/node_modules" node adamic/language/adapt/99-correctness-tsconfig-options-fresh/test.cjs TREE

The rows:

- `shape: the options copied into a fresh annotated {} and config reassigned to it` checks what the after pin puts
  where stock's statement stood, and that nothing else in the owner changed: exactly four statements, a const
  `compilerOptions: CompilerOptions` bound to an empty `{}`, an `assign` of `config.compilerOptions` into it, an
  `assign` of the implied options into it, neither with a type argument, then `config.compilerOptions` reassigned to it.
- Four witness rows load stock tsc 6.0.3's own bundle twice, once as shipped and once with the emitted `assign`
  statement replaced by the after pin's statements as tsc emits them, and compare what `convertToTSConfig` returns for a
  config parsed with `parseJsonConfigFileContent`: `config`'s own key order, the bag's own key order and prototype,
  and every value. The cases are implied options from `module: nodenext`, no implied options, `paths` with watch
  options, and `existingOptions` carrying `kind`.
- `key order: the cleared undefined keys, then the implied options` checks, stock and adapted, that the ten cleared
  keys are own keys holding `undefined`, that implied options follow them, that both key orders match, and that
  `compilerOptions` stays `config`'s first key.
- Two wrong versions are rows that pass only when exactly their named rows turn red. The in-place
  `assign(config.compilerOptions, ...)` left as stock has it turns only the shape row red. A fresh copy that drops the
  literal's keys, the four statements without the first `assign`, turns every row above red, the witnesses included.
- The snapshot rows read the applied tree's before and after snapshots, check them against the pins, apply the adapter
  to the before snapshot, replay it, run each refusal, and compare stock public declaration emit byte for byte.
