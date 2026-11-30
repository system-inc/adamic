# deriveRelated's prefilter mutants (#wavembw, wall 11)

Each row is in the machine form `cloud/gates/mutants-red.sh` runs by its name,
`internal/lower/related-prefilter.mutants.md:<row>`: its patch applies at the head, and its Red test goes red.

| Mutant | Patch | Red | Run | Edit | Failure |
|---|---|---|---|---|---|
| A. The prefilter always answering no | `internal/lower/mutants/related-prefilter-always-no.patch` | `TestRelatedPrefilterKeepsARelatedPair` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestRelatedPrefilterKeepsARelatedPair$'` | In deriveRelated, answer every pair past relatedShape unrelated, as though mayShareAllocation had said no. | Actual and View, which the checker relates, are never asked and answered unrelated, so an Actual no longer reaches a View. |
