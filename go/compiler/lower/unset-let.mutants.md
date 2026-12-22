# A let read before it's assigned (#2fpp499)

A let declared with a type and no value holds undefined until it's assigned, and tsc accepts a closure that reads it
first. Where a read isn't proven to come after an assignment, `lowering_unset_let.go` stores the let as its type or
undefined: a test of it sees undefined, a use of it stops loudly, and `.a` refuses the read.

Each row is in the machine form verify's Mutants step runs by its name,
`go/compiler/lower/unset-let.mutants.md:<row>`: its patch applied at the head, the named test goes red.

| Mutant | Patch | Red | Run | Red rows |
| --- | --- | --- | --- | --- |
| Every let trusted to be assigned before it is read, as main read it | `go/compiler/lower/mutants/unset-let-trusted.patch` | `TestUnsetLetUseStops` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/tests/oracle; go test ./go/tests/oracle/ -count=1 -run '^TestUnsetLetUseStops$'` | every row: the zero of the let's storage is read, and an object is a null pointer natively |
| A test of an unset let checked as a use is | `go/compiler/lower/mutants/unset-let-tests-checked.patch` | `TestUnsetLetAgreesWithNode` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/tests/oracle; go test ./go/tests/oracle/ -count=1 -run '^TestUnsetLetAgreesWithNode$'` | lazy_or, lazy_coalesce, lazy_if and the other tests: a correct program stops |
| An instance whose T admits undefined checked like any other, by its value and not its assignment | `go/compiler/lower/mutants/unset-let-instance-ignored.patch` | `TestUnsetLetAgreesWithNode` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/tests/oracle; go test ./go/tests/oracle/ -count=1 -run '^TestUnsetLetAgreesWithNode$'` | memoize_undefined: an assigned undefined stops as unset |
| The refusal in .a dropped | `go/compiler/lower/mutants/unset-let-refusal-dropped.patch` | `TestUnsetLetIsRefusedInAdamic` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/tests/oracle; go test ./go/tests/oracle/ -count=1 -run '^TestUnsetLetIsRefusedInAdamic$'` | each row lowers |
