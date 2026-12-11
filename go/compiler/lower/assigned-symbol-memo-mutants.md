# The assigned symbol memo: its mutants (#pv935yw)

predicateArguments asks `assignedSymbol`, which collects every symbol an identifier in the program assigns to into
`lowering.assignedSymbols` the first time it's asked. Three mutants in lowering_predicates.go's `assignedSymbol`, each applied
alone at b65d7026 (one commit on main 5f0b2152) and run with
`go test ./go/compiler/lower -run '^(TestAssignedSymbolAnswersAsAFreshLowering|TestPredicateCallbackContracts)$' -count=1 -v`
on a Linux cloud worker (go1.27.1, clang 20.1.8; evidence/compiler/assigned-symbol-memo 0e9e349a). Restored, both pass.

| Mutant                                                              | Red                                       | Failing line                                             |
| ------------------------------------------------------------------- | ----------------------------------------- | -------------------------------------------------------- |
| a. the walk reads `lowering.program.Files()[:1]`                    | TestAssignedSymbolAnswersAsAFreshLowering | `assignedThere alone: assigned=false, want true`         |
| b. `if lowering.assignedSymbols != nil { return false }` at the top | TestAssignedSymbolAnswersAsAFreshLowering | `assignedThere from the memo: assigned=false, want true` |
| c. `return len(lowering.assignedSymbols) > 0`                       | TestAssignedSymbolAnswersAsAFreshLowering | `readHere alone: assigned=true, want false`              |

TestPredicateCallbackContracts passed under all three, `reassigned` included: its program is one file with one
assignment, which each mutant still answers right.

The worker ran the test in predicates_proof_test.go at b65d7026. It moved to its own file, predicates_assigned_test.go,
unchanged, so it can't conflict with the predicate proof memo's test (f27967ea), which also appends to
predicates_proof_test.go.
