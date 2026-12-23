# Checked predicate in a conditional's branch mutants

checkedPredicateUnclassifiedUse reads a checked predicate's answer as a conditional's branch wherever the
conditional stands, because the checker narrows nothing by a conditional's value (#tpym95j). The pins
require the branch to lower in tsc's two shapes, and keep every other unread parent kind stopped.

| Mutant | Edit                                    | Patch                                                                              | Red                                           | Run                                                                                                                                                                        |
| ------ | --------------------------------------- | ---------------------------------------------------------------------------------- | --------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A      | Remove the conditional's branch return. | `go/compiler/lower/mutants/predicates-conditional-branch/drop-branch-return.patch` | `TestCheckedPredicateConditionalBranchIsRead` | `source go/setup/sandboxed-job.sh && sandboxed_products ./go/compiler/lower && go test -count=1 -run '^TestCheckedPredicateConditionalBranchIsRead$' ./go/compiler/lower/` |
| B      | Take the return for every parent kind.  | `go/compiler/lower/mutants/predicates-conditional-branch/every-parent-kind.patch`  | `TestCheckedPredicateUnreadShapesArePending`  | `source go/setup/sandboxed-job.sh && sandboxed_products ./go/compiler/lower && go test -count=1 -run '^TestCheckedPredicateUnreadShapesArePending$' ./go/compiler/lower/`  |

Read again.
