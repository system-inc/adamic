# Readiness in a statement inside an expression (#z2t9we7)

A void or never call used as a value, a write under a comma and `x ??= y` each hold a statement inside an expression.
The flow graph gives such a statement no instruction of its own, so the readiness pass transforms it with the
instruction that holds it, and takes away the readiness of every slot it writes before anything in that instruction is
read. `TestNestedStatementReadiness` holds each road to Node, or to its loud stop, on both backends.

Each row is in the machine form verify's Mutants step runs by its name,
`go/compiler/lower/readiness-nested-statements.mutants.md:<row>`: its patch applied at the head, the named test goes
red.

| Mutant                                                                                                   | Patch                                                                      | Red                            | Run                                                                                                                                                                                             | Red rows                                                                          |
| -------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------- | ------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------- |
| A statement inside an expression left untransformed, so its reads keep a placeholder no backend emits    | `go/compiler/lower/mutants/readiness-nested-statements-skipped.patch`      | `TestNestedStatementReadiness` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && go test ./go/tests/oracle/ -count=1 -run '^TestNestedStatementReadiness$'` | or_set, comma_set and the rest that read a slot there: no C for ir.PlaceholderUse |
| A write inside an expression ignored, so a slot it reset still counts as set                             | `go/compiler/lower/mutants/readiness-nested-writes-ignored.patch`          | `TestNestedStatementReadiness` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && go test ./go/tests/oracle/ -count=1 -run '^TestNestedStatementReadiness$'` | reset_in_comma and reset_behind_condition: the unset slot is read unchecked       |
| An assignment inside an expression keeping its dead-zone check, though it sets a slot with an unset flag | `go/compiler/lower/mutants/readiness-nested-assignment-kept-checked.patch` | `TestNestedStatementReadiness` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && go test ./go/tests/oracle/ -count=1 -run '^TestNestedStatementReadiness$'` | lazy_or and lazy_coalesce: Cannot access 'cache' before initialization            |
