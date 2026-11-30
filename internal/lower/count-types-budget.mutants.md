# Count targets' budget read and primitive prune mutants (#wavembw)

Each row is in the machine form `cloud/gates/mutants-red.sh` runs by its name,
`internal/lower/count-types-budget.mutants.md:<row>`: its patch applies at the head, and its Red test goes red.

| Mutant | Patch | Red | Run | Edit | Failure |
|---|---|---|---|---|---|
| A. The budget read dropped | `internal/lower/mutants/count-types-budget-read-dropped.patch` | `TestCountTypeTargetsStopWhereTheBudgetIsSpent` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestCountTypeTargetsStopWhereTheBudgetIsSpent$'` | In countTypeTargets' ask loop, never read the relation budget. | The 80-function program lowers past the budget planted spent after 2,500 asks, with no NotYet, and its matrix asks to its end. TestCountTypeTargetsFirstLinkStopsAtTheSpentBudget goes red too: every row is written. |
| B. The prune widened | `internal/lower/mutants/count-types-prune-widened.patch` | `TestCountTypeTargetsPrunePrimitiveTargets` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestCountTypeTargetsPrunePrimitiveTargets$'` | Prune every target with no call signature, not only primitives. | held's object and anything's {} have empty rows where asking gives every closure, and the prune skips four target classes, not two. |
