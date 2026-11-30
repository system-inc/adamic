# Held weak object read mutants (#facf3me)

A kept weak field whose type is the object keyword holds the record's value by its heap tag.
This row widens that membership test past the ruling. Its pin in TestWeakReadObjectPrimitiveStops
goes red when a number stored through the computed key survives the read.
The row is in the machine form `cloud/gates/mutants-red.sh` runs by its name,
`internal/oracle/records-weak-read-object.mutants.md:<row>`.
Written by the f32-build lane and checked to apply there, never run there.

| Mutant | Patch | Red | Run | Edit |
|---|---|---|---|---|
| A. The object member accepts primitives | `internal/lower/mutants/weak-read-object-admits-primitives.patch` | `TestWeakReadObjectPrimitiveStops` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_typescript_source && sandboxed_npm stage3/api stage3/typescript && sandboxed_products ./internal/oracle; go test ./internal/oracle/ -count=1 -run '^TestWeakReadObjectPrimitiveStops$'` | The object arm in weakUnionRecordRead always succeeds, so a computed-key number survives the membership check. |
| B. The object member accepts null | `internal/lower/mutants/weak-read-object-admits-null.patch` | `TestWeakReadObjectNullStops` | `source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && sandboxed_typescript_source && sandboxed_npm stage3/api stage3/typescript && sandboxed_products ./internal/oracle; go test ./internal/oracle/ -count=1 -run '^TestWeakReadObjectNullStops$'` | The object arm replaces its non-null test with true, so a computed-key null survives the membership check. |
