# A destructured parameter asked whether it's this (#rvqfsw2)

A parameter written as a pattern has no name to read as text, and `Text()` panics on one. Every check for a this
parameter in `go/compiler/lower` goes through the checker's own `ast.IsThisParameter`, which reads the name only when
it's an identifier. The helper is in the cohere submodule, so the mutant puts the unguarded read back where
`functionValue` asks. The pins are `go/tests/oracle/testdata/destructured_parameter`.

Each row is in the machine form verify's Mutants step runs by its name,
`go/compiler/lower/destructured-parameter.mutants.md:<row>`: its patch applied at the head, the named test goes red.

| Mutant                                                                              | Patch                                                              | Red                                     | Run                                                                                                                                                                                                    | Red rows                                                               |
| ----------------------------------------------------------------------------------- | ------------------------------------------------------------------ | --------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------- |
| A pattern's text read to ask whether a function passed by name has a this parameter | `go/compiler/lower/mutants/destructured-parameter-name-read.patch` | `TestDestructuredParameterPassedByName` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api; go test ./go/tests/oracle/ -count=1 -run '^TestDestructuredParameterPassedByName$'` | every program that passes such a function by name: the compiler panics |
