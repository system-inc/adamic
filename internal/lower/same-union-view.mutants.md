# Same-union view mutants

Each change ran alone, its pin run by name, on Loom job J-tfpzjxs (kind mutant, adamic
c69096ac, sealed): every same-union pin passed unmodified in both .a and .ts first, then each
mutant's pin went red at the line below and the edit was undone before the next. A to C were
first run by the Codex build through a Go overlay; J-tfpzjxs is the record.

| Mutant | Edit | Red test and failure |
|---|---|---|
| A. Accept equal arm sets | In `sameUnionView`, filter the nullish difference as before, then compare union member sets instead of checker identity. | `TestInvarianceSameUnionViewStillJudgesDifferentIdentity` fails at `invariance_same_union_test.go:102` in both dialects. The two distinct named unions lower with no refusal. |
| B. Unregister 3350 | Delete the `narrowedArmReadGap` registration. | `TestInvarianceSameUnionViewDependsOnNarrowedArm` fails at `invariance_same_union_test.go:60` in both dialects. The stale arm read lowers with no diagnostic. |
| C. Allow nullish removal | Delete the early return for `sourceNullish&^viewNullish != 0` in `sameUnionView`. | `TestInvarianceSameUnionViewStillJudgesNullishRemoval` fails at `invariance_same_union_test.go:76`. Both undefined and null bypass the arm-by-arm judgment in both dialects. |
| D. Element check below the skip | In `widenedArguments`, drop the mutable element's assignability check, so the element recurses into `widened` unasked. | `TestInvarianceSameUnionViewStillJudgesContainerElement` fails at `invariance_same_union_test.go:140` in both dialects and both roads: `(Flow \| undefined)[]` over a `Flow[]`, pushed through directly or through a view of the object holding it (Language's a02 and a05), reaches the skip and lowers. |
| E. Skip the added arm's fields | In the loop in `sameUnionView`, remove `!l.unionAdditionHasNoSharedField(member, source) \|\| ` from the refusal condition. | `TestInvarianceSameUnionViewRefusesAdditions/array_length` fails at `invariance_same_union_test.go:227` in both dialects. The view lowers even though a source arm declares `length`. |
| F. Admit other added arms | In `unionAdditionDistinguishable`, change its final `return false` to `return true`. | `TestInvarianceSameUnionViewRefusesAdditions/object` fails at `invariance_same_union_test.go:227` in both dialects. The view with the added interface lowers. |
| G. Compare filtered member sets | In `sameUnionView`, replace both `from == to` comparisons with `equalArms(from, to)`, `kept != from` with `!equalArms(kept, from)`, and the final identity comparison with `equalArms` on the same two filtered types. `equalArms` compares by identity for a non-union operand. For two unions it checks equal member counts and that every left member is in the right union by identity. | `TestInvarianceSameUnionViewStillJudgesDifferentIdentity` fails at `invariance_same_union_test.go:102` in both dialects. The two distinct named unions lower with no refusal. |
| H. Skip the runtime proof for arrays | In the array branch of `unionAdditionDistinguishable`, remove the final disjunct `!l.arrayExcludedArm(arm)` and its preceding `\|\|`. | `TestInvarianceSameUnionViewRefusesArrayStoredTag` (P8) fails at `invariance_same_union_test.go:281` in both dialects. The program lowers because the added array shares no fields and the runtime proof was skipped. `TestInvarianceSameUnionViewRequiresArrayProof` (P7) also fails at `invariance_same_union_test.go:255` in both dialects. Its proof assertion detects the missing check while condition 2 still refuses the program. |

E to H were run individually through temporary Go overlays. Each overlay was
removed after its pin failed in both dialects.

As a baseline, remove the entire skip from `widened`. The admission pin fails
at `invariance_same_union_test.go:30` in both dialects. The old refusal says
`Flow seen as Flow | undefined, which can write string[] | undefined where string[] is read`.
The dependence fixture stops at its optional view before the stale read. The
distinct-identity and nullish-removal pins still pass.
