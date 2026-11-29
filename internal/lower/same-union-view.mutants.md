# Same-union view mutants

Each change ran alone, its pin run by name, on Loom job J-tfpzjxs (kind mutant, adamic
c69096ac, sealed): every same-union pin passed unmodified in both .a and .ts first, then each
mutant's pin went red at the line below and the edit was undone before the next. A to C were
first run by the Codex build through a Go overlay; J-tfpzjxs is the record. Each row is in the machine form `cloud/gates/mutants-red.sh` runs by its name,
`internal/lower/same-union-view.mutants.md:<row>`: its patch applies at the head, and its Red test goes red. The
failure lines are #qjcwp8v's head's, B's measured on J-dvm3935.

| Mutant | Patch | Red | Run | Edit | Failure |
|---|---|---|---|---|---|
| A. Accept equal arm sets | `internal/lower/mutants/same-union-view-a.patch` | `TestInvarianceSameUnionViewStillJudgesDifferentIdentity` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower && go test ./internal/lower/ -count=1 -run '^TestInvarianceSameUnionViewStillJudgesDifferentIdentity$'` | In `sameUnionView`, filter the nullish difference as before, then compare the filtered unions' member lists instead of checker identity. | Fails at `invariance_same_union_test.go:142` in both dialects. The two distinct named unions lower with no refusal. |
| B. Unregister 3350 | `internal/lower/mutants/same-union-view-b.patch` | `TestInvarianceSameUnionViewDependsOnNarrowedArm` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower && go test ./internal/lower/ -count=1 -run '^TestInvarianceSameUnionViewDependsOnNarrowedArm$'` | Delete the `narrowedArmReadGap` registration. | Fails at `invariance_same_union_test.go:100` on every row, .a no longer refused at the read (the original meets #svtsk2x's gap at main.a:10:6 instead), and at `:87` on the assigned stale row, whose read lowers with no view and prints false on release and sanitized native where Node prints undefined (J-dvm3935, #qjcwp8v's head). |
| C. Allow nullish removal | `internal/lower/mutants/same-union-view-c.patch` | `TestInvarianceSameUnionViewStillJudgesNullishRemoval` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower && go test ./internal/lower/ -count=1 -run '^TestInvarianceSameUnionViewStillJudgesNullishRemoval$'` | Delete the early return for `sourceNullish&^viewNullish != 0` in `sameUnionView`. | Fails at `invariance_same_union_test.go:116`. Both undefined and null bypass the arm-by-arm judgment in both dialects. |
| D. Element check below the skip | `internal/lower/mutants/same-union-view-d.patch` | `TestInvarianceSameUnionViewStillJudgesContainerElement` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower && go test ./internal/lower/ -count=1 -run '^TestInvarianceSameUnionViewStillJudgesContainerElement$'` | In `widenedArguments`, drop the mutable element's assignability check, so the element recurses into `widened` unasked. | Fails at `invariance_same_union_test.go:180` in both dialects and both roads: `(Flow \| undefined)[]` over a `Flow[]`, pushed through directly or through a view of the object holding it (Language's a02 and a05), reaches the skip and lowers. |

As a baseline, remove the entire skip from `widened`. The admission pin fails
at `invariance_same_union_test.go:30` in both dialects. The old refusal says
`Flow seen as Flow | undefined, which can write string[] | undefined where string[] is read`.
The dependence fixture stops at its optional view before the stale read. The
distinct-identity and nullish-removal pins still pass.
