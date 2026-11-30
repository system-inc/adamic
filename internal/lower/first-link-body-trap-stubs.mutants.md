# A body trap's stubs of its unit (#wavembw, wall 12 D)

Each row is in the machine form `cloud/gates/mutants-red.sh` runs by its name,
`internal/lower/first-link-body-trap-stubs.mutants.md:<row>`: its patch applies at the head, and its Red test goes red.

| Mutant | Patch | Red | Run | Edit | Failure |
|---|---|---|---|---|---|
| A. A body trap stubbing only what its own lowering made | `internal/lower/mutants/first-link-body-trap-from-only.patch` | `TestFirstLinkBodyTrapStubsAnEarlierInstance` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestFirstLinkBodyTrapStubsAnEarlierInstance$'` | In firstLinkBody's trap, stub only the functions lowered from the index the body began at, as before the fix, in place of every function functionNodes places in the unit. | pick_0, pick<number>'s instance, lowered whole before pick<string>'s chain trapped pick in a body, keeps its real body inside the trapped unit. |
