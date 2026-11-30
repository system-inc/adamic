# First link's forwarded-frame pass-over mutants (#wavembw)

Each row is in the machine form `cloud/gates/mutants-red.sh` runs by its name,
`internal/lower/first-link-forwarded-frame.mutants.md:<row>`: its patch applies at the head, and its Red test goes red.
Both were first run together on Loom job J-qj1ehk6, each pin passing unmutated first, then each mutant's pins going
red and the edit undone before the next.

| Mutant | Patch | Red | Run | Edit | Failure |
|---|---|---|---|---|---|
| A. The pass-over dropped | `internal/lower/mutants/forwarded-frame-skip-dropped.patch` | `TestFirstLinkForwardedCallbackOfATrappedUnitIsPassedOver` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestFirstLinkForwardedCallbackOfATrappedUnitIsPassedOver$'` | In graphTypes' forwarded-frame loop, never pass over a closure in a trapped unit. | make's callback, inside make trapped by its Math.random, is an Echo, and findCycles' judgment is abandoned. TestFirstLinkLiveForwardedCallbackIsStillJudged goes red too: the rerun meets the live callback again, a repeat passed over and counted (a Gap before #wavembw wall 12 A). |
| B. The pass-over widened | `internal/lower/mutants/forwarded-frame-skip-widened.patch` | `TestFirstLinkLiveForwardedCallbackIsStillJudged` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestFirstLinkLiveForwardedCallbackIsStillJudged$'` | Pass over every closure once any unit is trapped. | The live make's callback goes unjudged once trapped traps, so its findCycles row is missing. |
