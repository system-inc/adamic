# 99-readonly-family3-implements-types: the plants of its output test

The adapter makes getImplementsTypes' push a spread, and the two differ only for a second holder of the array between
two of its writes. `test.cjs` drives both forms and says why tsc makes no such holder (TestNothingHoldsTheArray). Each
row's patch changes the adapter to write a different output, so the apply still passes and `test.cjs` reads the
mutated `-after` ref. Verify's Mutants step runs a row by its name,
`adamic/language/adapt/99-readonly-family3-implements-types/test.mutants.md:<row>`.

- `second-holder` is the holder the ruling asks to see (#5twjs0g): the equal branch also stores the fresh array on the
  class's type. In the push form that holder reads every implements type, and in the spread form only the first, so
  TestBothFormsAgree reads `heldImplementsTypes` as two arrays and is red at the class with two implements types.
  TestNothingHoldsTheArray and TestTwoEditsInPlace are red with it, and so is TestImplementsTypesReplay, whose
  second run the patched adapter refuses, its equal branch no longer the one statement it expects.
- `last-only` is the reviewer's writer on #k8ed1f2, which keeps the last implements type alone. TestBothFormsAgree is
  red at the class with two implements types, and TestTwoEditsInPlace with it. The lane's
  TestTwoImplementsTagsKeepBothInTheDeclaration is red on the same writer (go/progress/adapted_tree).

| Mutant        | Edit                                                                                                  | Patch                                                                                    | Red                  | Run                                                                                                                                                                                                                                                                                                             |
| ------------- | ----------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------- | -------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| second-holder | Gives the array a second holder, the class's type, in the equal branch, so a push grows what it holds | `adamic/language/adapt/99-readonly-family3-implements-types/mutants/second-holder.patch` | `TestBothFormsAgree` | `source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_typescript_source && tree=$(mktemp -d)/tree && bash adamic/language/apply.sh "$tree" && NODE_PATH="$PWD/adamic/language/api/node_modules" node adamic/language/adapt/99-readonly-family3-implements-types/test.cjs "$tree"` |
| last-only     | Writes the unequal branch as `resolvedImplementsTypes = [implementsType]`, the last type alone        | `adamic/language/adapt/99-readonly-family3-implements-types/mutants/last-only.patch`     | `TestBothFormsAgree` | `source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_typescript_source && tree=$(mktemp -d)/tree && bash adamic/language/apply.sh "$tree" && NODE_PATH="$PWD/adamic/language/api/node_modules" node adamic/language/adapt/99-readonly-family3-implements-types/test.cjs "$tree"` |
