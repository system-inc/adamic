# checkFlowLiveness' pass-over of a trap's stub (#wavembw, wall 12 C)

Each row is in the machine form `cloud/gates/mutants-red.sh` runs by its name,
`internal/lower/first-link-flow-liveness.mutants.md:<row>`: its patch applies at the head, and its Red test goes red.

| Mutant | Patch | Red | Run | Edit | Failure |
|---|---|---|---|---|---|
| A. The stub's pass-over removed | `internal/lower/mutants/first-link-flow-liveness-stub-pass-over-removed.patch` | `TestFirstLinkFlowLivenessPassesOverAStubNamedLate` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestFirstLinkFlowLivenessPassesOverAStubNamedLate$'` | In checkFlowLiveness, hold every function a graph took to never run and that's named now to the compiler bug, a trap's stub body included. | The stub row fails: replace, whose body is the stub, named by a view contract's function table after the graph was built, is the compiler bug. |
