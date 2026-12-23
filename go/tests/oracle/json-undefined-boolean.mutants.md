# JSON.stringify over a boolean set to undefined (#c667tnx)

A copy keeps the shape it was made with, so a slot JSON describes as a boolean can hold undefined, written through a
wider type. `scalar` in `go/compiler/native_runtime/c/json_stringify.c` asks the slot's byte before it's loaded as a
bool. The pins are in `go/tests/oracle/json_undefined_boolean_test.go`.

Each row is in the machine form verify's Mutants step runs by its name,
`go/tests/oracle/json-undefined-boolean.mutants.md:<row>`: its patch applied at the head, the named test goes red.

| Mutant                                               | Patch                                                               | Red                                       | Run                                                                                                                                                                                                                                              |
| ---------------------------------------------------- | ------------------------------------------------------------------- | ----------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| The slot's description trusted for the byte it holds | `go/tests/oracle/mutants/json-undefined-boolean/slot-trusted.patch` | `TestJsonLeavesOutABooleanSetToUndefined` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/tests/oracle; go test ./go/tests/oracle/ -count=1 -run '^TestJsonLeavesOutABooleanSetToUndefined$'` |
