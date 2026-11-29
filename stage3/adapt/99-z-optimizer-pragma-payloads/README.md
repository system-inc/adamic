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
optional factory, and the check directives have empty object payloads. The three
checker calls have an erased non-null assertion to retain their runtime argument,
including undefined on recovery. The JSX utility already handles missing values.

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
builder, table-name, table-spec and reader drift. It compares stock and adapted
`createSourceFile` pragma JSON, own key order and diagnostics on all nine names,
duplicate entries, absent attributes and malformed JSX. The pragma types are
internal and absent from the checked-in public declaration baseline.
