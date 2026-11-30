# nodeFSDirectoryClosureABI's rowless calls mutant (#wavembw)

Each row is in the machine form `cloud/gates/mutants-red.sh` runs by its name,
`internal/lower/nodefs-rowless-closure-abi.mutants.md:<row>`: its patch applies at the head, and its Red test goes red.

| Mutant | Patch | Red | Run | Edit | Failure |
|---|---|---|---|---|---|
| A. The rowless call read as the nil row | `internal/lower/mutants/nodefs-rowless-row-nil.patch` | `TestNodeFSRealpathRowlessCallStopsAtTheGuard` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestNodeFSRealpathRowlessCallStopsAtTheGuard$'` | In nodeFSDirectoryClosureABI, read a call ClosureTargets leaves Unknown by its key's row even where the key has none, so its targets are the nil row. | The hand-built lowering's call through a parameter, two arguments keyed by a type with no row, reads the nil row, judges no host, and nodeFSDirectoryClosureABI returns nil where the guard's NotYet is wanted. |
