# checkRangeUnionReads gathered in a first link (#wavembw wall 12 A, its second head)

Each row is in the machine form `cloud/gates/mutants-red.sh` runs by its name,
`internal/lower/first-link-range-union-gathered.mutants.md:<row>`: its patch applies at the head, and its Red test goes red.

| Mutant | Patch | Red | Run | Edit | Failure |
|---|---|---|---|---|---|
| A. The gather off in trap mode | `internal/lower/mutants/first-link-range-union-gather-off.patch` | `TestFirstLinkRangeUnionReadsGatherEveryFinding` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestFirstLinkRangeUnionReadsGatherEveryFinding$'` | In checkRangeUnionReads, stop at the first finding in a first link too, as any other lowering does. | firstLinkPass runs the pass again for each finding, three runs where it wants two, and other's row isn't Suspect. |
| B. The run again dropped | `internal/lower/mutants/first-link-range-union-run-again-dropped.patch` | `TestFirstLinkRangeUnionStopInALiveHelperTrapsEveryOwner` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestFirstLinkRangeUnionStopInALiveHelperTrapsEveryOwner$'` | In checkRangeUnionReads, never ask firstLinkPass to run the gathered pass again. | Both owners of the live helper trap in the one run, which never runs again: one run where the pin wants two. |
