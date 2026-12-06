# Checked predicate in a conditional's branch mutants

checkedPredicateUnclassifiedUse reads a checked predicate's answer as a conditional's branch wherever the
conditional stands, because the checker narrows nothing by a conditional's value (#tpym95j). The pins
require the branch to lower in tsc's two shapes, and keep every other unread parent kind stopped.

| Mutant | Edit                                    | Patch                                                                           | Red                                           | Run                                                                                                                                                               |
| ------ | --------------------------------------- | ------------------------------------------------------------------------------- | --------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A      | Remove the conditional's branch return. | `internal/lower/mutants/predicates-conditional-branch/drop-branch-return.patch` | `TestCheckedPredicateConditionalBranchIsRead` | `source cloud/sandboxed-job.sh && sandboxed_products ./internal/lower && go test -count=1 -run '^TestCheckedPredicateConditionalBranchIsRead$' ./internal/lower/` |
| B      | Take the return for every parent kind.  | `internal/lower/mutants/predicates-conditional-branch/every-parent-kind.patch`  | `TestCheckedPredicateUnreadShapesArePending`  | `source cloud/sandboxed-job.sh && sandboxed_products ./internal/lower && go test -count=1 -run '^TestCheckedPredicateUnreadShapesArePending$' ./internal/lower/`  |
