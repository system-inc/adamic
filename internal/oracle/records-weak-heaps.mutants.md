# Weak heap read mutants (#gshbgts)

A weak field read beside records reads a class instance or an Error that reaches the weak type by name, with Node's
`[[Get]]` meaning, inside `weak_field_read` (internal/lower/weak_field_heaps.go): an own field, else the prototype
chain's getter called on every read, else undefined. Each row undoes one half of that, and its pin in
TestWeakReadHeapsAgreeWithNode, held to Node on both backends, goes red. Each row is in the machine form
`cloud/gates/mutants-red.sh` runs by its name, `internal/oracle/records-weak-heaps.mutants.md:<row>`: its patch applies at
the head, and its Red test goes red. Written by the f32-heaps lane and checked to apply there, never run there; the rows'
Loom jobs are the record.

| Mutant | Patch | Red | Run | Edit |
|---|---|---|---|---|
| A. The class-instance stop restored | `internal/lower/mutants/weak-heaps-restore-instance-stop.patch` | `TestWeakReadHeapsAgreeWithNode/scalars` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_typescript_source && sandboxed_npm stage3/api stage3/typescript && sandboxed_products ./internal/oracle; go test ./internal/oracle/ -count=1 -run '^TestWeakReadHeapsAgreeWithNode$/^scalars$'` | The class-instance branch is left out, so the instance reaches the old storage stop and the program exits 70 after printing its two keys. |
| B. A getter's value cached per helper | `internal/lower/mutants/weak-heaps-cache-getter.patch` | `TestWeakReadHeapsAgreeWithNode/counter` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_typescript_source && sandboxed_npm stage3/api stage3/typescript && sandboxed_products ./internal/oracle; go test ./internal/oracle/ -count=1 -run '^TestWeakReadHeapsAgreeWithNode$/^counter$'` | The getter's first result is kept and returned on the next read, so the counter prints 1 twice where Node prints 1 then 2. |
