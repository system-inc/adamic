# A stop in a helper's code at each of its live owners in a first link (#wavembw wall 14, the sixth head)

Each row is in the machine form `cloud/gates/mutants-red.sh` runs by its name,
`internal/lower/first-link-helper-owners.mutants.md:<row>`: its patch applies at the head, and its Red test goes red.

| Mutant | Patch | Red | Run | Edit | Failure |
|---|---|---|---|---|---|
| A. The placement back at the maker | `internal/lower/mutants/first-link-helper-owners-at-the-maker.patch` | `TestFirstLinkHelperStopTrapsEveryLiveCaller` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestFirstLinkHelperStopTrapsEveryLiveCaller$'` | In stopWheres, place a stop in a helper's code at the unit that made it, as before. | The stop lands in width, trapped by the earlier pass: an Echo row, which the pin's first assertion names. |
| B. The transitive step dropped | `internal/lower/mutants/first-link-helper-owners-transitive-dropped.patch` | `TestFirstLinkHelperThroughAHelperTrapsItsOwners` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestFirstLinkHelperThroughAHelperTrapsItsOwners$'` | In firstLinkHelperOwnerWheres, don't follow a use from another helper to that helper's owners. | The inner helper's only owner is width, trapped already, so its stop is placed at width: an Echo row, which the pin's first assertion names. |
