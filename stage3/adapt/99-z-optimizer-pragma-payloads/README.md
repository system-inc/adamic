# Construct pragma payloads by name

Measurement head for the Nov 29 fixed-payload decision. The adapter follows the
existing table and kind checks with a dispatch on the lowercased pragma name.
Each push pairs a literal name with that member's own arguments and original
range. The XML builders retain spec order, skip missing optional keys, and
preserve the original regular expressions, empty capture handling and spans.
Pragma grouping and the XML-first routing remain the same.

The positional builder returns a fresh empty object for missing capture text.
For truthy capture text the first token must be nonempty, as in the original
helper. This preserves malformed JSX entries, including the absence of an own
`factory` key. The four JSX payload types describe that recovery case with an
optional factory, and the check directives have empty object payloads. The JSX utility already handles missing values. The re-cut preserves
`isCommentPragmaName` and both own-key guards from
`99-seats-yt4k145-dynamic-key-members` verbatim, before either table lookup.

## Optional checker reads

The three former non-null assertions in `src/compiler/checker.ts` are now
ordinary optional reads. At each site, the assignment tests
`arguments.factory === undefined` and stores `undefined` on that branch.
An empty string still goes to `parseIsolatedEntityName`.

| Reader | Argument | Missing argument |
| --- | --- | --- |
| `getJsxNamespace` (fragment branch) | `chosenPragma.arguments.factory` on the selected `jsxfrag` payload | The factory assignment stores `undefined`; the existing truthiness check skips deriving the namespace and proceeds to `getJsxFragmentFactoryEntity(location)`. |
| `getLocalJsxNamespace` | `chosenPragma.arguments.factory` on the selected `jsx` payload | The factory assignment stores `undefined`; the existing truthiness check skips deriving a local namespace. |
| `getJsxFragmentFactoryEntity` | `jsxFragPragma.arguments.factory` on the selected `jsxfrag` payload | The factory assignment stores `undefined` and the reader returns it from the pragma-present branch. |


Family 142 is retired because its only pragma count reader was the former
positional loop. Family 41 checks the pre-142 loop text and retains its regex
literals. The new adapter pins the builder text, table names and values, spec,
kind enum, matcher, routing regexes, grouping and edited checker calls. It
checks all inputs before writes and accepts a byte-identical replay.

Run against a full Stage 3 apply and the stock compiler's CommonJS emission of
the adapted compiler project. Use the Stage 3 API lockfile's modules for
`NODE_PATH`.

```sh
export NODE_PATH=/absolute/path/to/stage3/api/node_modules
tree=/absolute/path/to/adapted-tree
out=$(mktemp -d)
node "$NODE_PATH/typescript/lib/tsc.js" -p "$tree/src/compiler" \
    --typeRoots "$NODE_PATH/@types" --outDir "$out" --composite false \
    --isolatedDeclarations false --emitDeclarationOnly false \
    --declaration false --declarationMap false --sourceMap false
node stage3/adapt/99-z-optimizer-pragma-payloads/test.cjs "$tree" "$out/compiler/parser.js"
```

The test checks the adapter's before/after snapshots, replay and refusal on
builder, membership guard, membership helper, table-name, table-spec and reader drift. It compares stock and adapted
`createSourceFile` pragma JSON, own key order and diagnostics on all nine names,
duplicate entries, absent attributes and malformed JSX. The pragma types are
internal and absent from the checked-in public declaration baseline.
`check-api-baselines.cjs TREE BEFORE_EMIT AFTER_EMIT` compares that baseline
to the pre-adapter snapshot and checks declarations from the same compiler build before
and after this adapter. For these two emits use `--declaration true` in
the command above and separate output directories.

The companion `probes/missing-jsx-factory.ts` drives the fragment-entity
reader's pragma-present branch with a missing factory, a present factory,
and the configured fallback when no pragma exists. With an Adamic binary
built from this checkout, compare these three observations.

```sh
probe="$PWD/stage3/adapt/99-z-optimizer-pragma-payloads/probes/missing-jsx-factory.ts"
node oracle/node.mjs "$probe" > "$out/node.txt"
adamic js "$probe" > "$out/probe.mjs"
node oracle/node.mjs "$out/probe.mjs" > "$out/js.txt"
adamic build "$probe" -o "$out/probe" --sanitize
ASAN_OPTIONS=detect_leaks=1 UBSAN_OPTIONS=halt_on_error=1 "$out/probe" > "$out/native.txt"
cmp "$out/node.txt" "$out/js.txt"
cmp "$out/node.txt" "$out/native.txt"
```
