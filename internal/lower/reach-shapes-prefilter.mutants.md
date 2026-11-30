# reachLinks' shapes road prefilter mutants (#wavembw, wall 11)

Each row is in the machine form `cloud/gates/mutants-red.sh` runs by its name,
`internal/lower/reach-shapes-prefilter.mutants.md:<row>`: its patch applies at the head, and its Red test goes red.

| Mutant | Patch | Red | Run | Edit | Failure |
|---|---|---|---|---|---|
| A. The prefilter always answering no | `internal/lower/mutants/reach-shapes-prefilter-always-no.patch` | `TestReachShapesPrefilterKeepsARelatedPair` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestReachShapesPrefilterKeepsARelatedPair$'` | In reachLinks' shapes road, skip every shape as though mayBeSeenAs had said no. | Actual, which the checker takes as a View, is never asked or linked, so a View no longer reaches the Target an Actual holds. |
