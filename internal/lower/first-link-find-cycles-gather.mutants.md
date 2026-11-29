# First link's findCycles gather mutants (#wavembw, wall 9)

Each row is in the machine form `cloud/gates/mutants-red.sh` runs by its name,
`internal/lower/first-link-find-cycles-gather.mutants.md:<row>`: its patch applies at the head, and its Red test goes red.
Both were first run on Loom job J-PENDING, each pin passing unmutated first, then each mutant's pin going red and the
edit undone before the next.

| Mutant | Patch | Red | Run | Edit | Failure |
|---|---|---|---|---|---|
| A. The gather stops at the first finding | `internal/lower/mutants/find-cycles-gather-first-only.patch` | `TestFirstLinkFindCyclesRunsOnceForFindingsAcrossArms` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestFirstLinkFindCyclesRunsOnceForFindingsAcrossArms$'` | cycleFinder.stop returns every finding at once, as any lowering but a first-link one does. | findCycles runs four times for its three rows, once for each trap and once more, where the gather runs it once. |
| B. The run again keeps the graph the first run marked | `internal/lower/mutants/find-cycles-rerun-keeps-graph-types.patch` | `TestFirstLinkFindCyclesRunAgainStartsAfresh` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestFirstLinkFindCyclesRunAgainStartsAfresh$'` | findCyclesFromStart puts back every mark but GraphTypes. | The run again has no seed, so graphTypes never assigns GraphTypes and the first run's Link stands: jsonReferenceReach meets trapped's and live's JSON.stringify as reaching a graph type, Echoes inside trapped units, and the program keeps a GraphTypes the stubbed program doesn't have. |
