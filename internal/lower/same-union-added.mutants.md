# Same-union added-member mutants

The pins require the field check, keep other added arms refused, preserve checker identity,
and require a runtime proof before admitting an added array.

| Mutant | Edit | Patch | Red | Run |
|---|---|---|---|---|
| E | Remove the check for shared fields and index signatures. | `internal/lower/mutants/same-union-added/drop-field-check.patch` | `TestInvarianceSameUnionViewRefusesAdditions` | `source cloud/sandboxed-job.sh && sandboxed_products ./internal/lower && go test -count=1 -run '^TestInvarianceSameUnionViewRefusesAdditions$' ./internal/lower/` |
| F | Return true for added arms outside the primitive and array cases. | `internal/lower/mutants/same-union-added/allow-other-arms.patch` | `TestInvarianceSameUnionViewRefusesAdditions` | `source cloud/sandboxed-job.sh && sandboxed_products ./internal/lower && go test -count=1 -run '^TestInvarianceSameUnionViewRefusesAdditions$' ./internal/lower/` |
| G | Compare the filtered union with the source by member set in the added path. | `internal/lower/mutants/same-union-added/compare-member-sets.patch` | `TestInvarianceSameUnionViewAddedKeepsIdentity` | `source cloud/sandboxed-job.sh && sandboxed_products ./internal/lower && go test -count=1 -run '^TestInvarianceSameUnionViewAddedKeepsIdentity$' ./internal/lower/` |
| H | Remove the arrayExcludedArm requirement for each source arm. | `internal/lower/mutants/same-union-added/drop-array-proof.patch` | `TestInvarianceSameUnionViewRefusesArrayStoredTag` | `source cloud/sandboxed-job.sh && sandboxed_products ./internal/lower && go test -count=1 -run '^TestInvarianceSameUnionViewRefusesArrayStoredTag$' ./internal/lower/` |
