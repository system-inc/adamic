# Optional cast fallthrough mutants

Each run replaced one line in a copy through a Go overlay and ran the listed
subtests of `TestOptionalCastFallthrough` with `ADAMIC_GATE_UNCACHED=1` and
`-count=1`. Each exited 1 at a test assertion. The unmutated oracle passed.

| Mutant | Result | Subtests | Observation |
| --- | --- | --- | --- |
| M1 | RED | `flags.ts`, `kind.ts`, `package.ts`, `wider.ts` | Rule 3300 refused the optional field as absent from the structural source. |
| M2 | RED | `write_hidden.ts` | Lowering returned no refusal for the write to `y`. |
| M3 | RED | `flags.ts`, `kind.ts`, `package.ts`, `wider.ts` | The cast refused an unproven relation because the optional field had no proven compatible presence/type. |
| M4 | RED | `flags.a` | The cast reached the missing-view NotYet. The test requires the original optional-relation refusal. |
| M5 | RED | `no_view.ts` | Lowering returned no refusal for `inner.y`. |

In `no_view.ts`, the readonly `inner` goes from `Base` to `Base | Wider`.
Rule 3300 finds the exact `Base` member and records no view. The relation
proof also visits `Wider` and finds its optional `y`. The parent commit
`0ae499be` admitted the cast and printed `1` on both backends by reading
the common field `x`.

## Exact replacements

M1 in `optionalAtSite` in `internal/lower/optional_widening.go`

```diff
-site = &relationSite{value: node, operand: as.Expression, target: castType}
+site = nil
```

M2 in `viewWriteReceiverTypeID` in `internal/lower/view_optional_writes.go`

```diff
-id := l.viewReceiverTypeID(l.checker.GetTypeAtLocation(receiver))
+id := 0
```

M3 in `optionalOnlyRelationFailure` in `internal/lower/proven_relations.go`

```diff
-return (l.checker.IsTypeAssignableTo(source, target) || l.checker.IsTypeAssignableTo(l.checker.GetWidenedType(source), target)) &&
+return false && (l.checker.IsTypeAssignableTo(source, target) || l.checker.IsTypeAssignableTo(l.checker.GetWidenedType(source), target)) &&
```

M4 in `checkedAssertionSource` in `internal/lower/non_null.go`

```diff
-return strings.HasSuffix(l.program.FileName(ast.GetSourceFileOfNode(node)), ".ts")
+return strings.HasSuffix(l.program.FileName(ast.GetSourceFileOfNode(node)), "")
```

M5 in `requireOptionalCastView` in `internal/lower/relation_views.go`

```diff
-if l.castHasRelationView(node, concreteTarget) {
+if l.optionalOnlyRelationFailure(expression, target) {
```
