# nodeFSDirectoryClosureABI's rowless calls mutant (#wavembw)

Each row is in the machine form `cloud/gates/mutants-red.sh` runs by its name,
`internal/lower/nodefs-rowless-closure-abi.mutants.md:<row>`: its patch applies at the head, and its Red test goes red.

| Mutant | Patch | Red | Run | Edit | Failure |
|---|---|---|---|---|---|
| A. The rowless call read as the nil row | `internal/lower/mutants/nodefs-rowless-row-nil.patch` | `TestNodeFSRealpathRowlessCallStopsAtTheGuard` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_npm stage3/api && sandboxed_products ./internal/lower; go test ./internal/lower/ -count=1 -run '^TestNodeFSRealpathRowlessCallStopsAtTheGuard$'` | In nodeFSDirectoryClosureABI, read a call ClosureTargets leaves Unknown by its key's row even where the key has none, so its targets are the nil row. | A realpathSync host passed through a generic parameter reaches a call no host is judged at, and none of the three generic programs stops with the guard's words. |
