# Annotate the local antecedent in checkIfExpressionRefinesParameter

The maintainers approved this one-line local type on Nov 29, 2026. The
adapter annotates `antecedent` as `FlowNode | undefined`. It locates the
reviewed initializer through the stock TypeScript 6.0.3 AST and requires
exactly one matching declaration in `checkIfExpressionRefinesParameter`.

The annotation gives the short-circuit initializer one contextual type.
It clears two relations at `checker.ts:39546:28` and one at
`checker.ts:39547:13`. Those relations mix two sets of flow-node object
arms. One drops `undefined` and the other two narrow to the smaller arm
set. Both shapes fall outside `sameUnionView`.

The initializer and emitted JavaScript are unchanged. The local lives
in an unexported checker function, so the public declarations are
unchanged. A second apply writes nothing.

Run the snapshot test against a tree produced by `adamic/language/apply.sh` with
the pinned API packages installed.

```sh
adapter=adamic/language/adapt/99-z-optimizer-antecedent-local-type
NODE_PATH="$PWD/adamic/language/api/node_modules" node "$adapter/test.cjs" "$APPLIED_TREE"
```
