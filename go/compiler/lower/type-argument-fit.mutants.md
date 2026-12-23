# How a type argument stores its fields and elements (#gwy340q)

A generic body is typed by its type parameter's bound, so it reads a field of a `T` as the bound holds it. Where the
caller's own type holds the field otherwise, a bare number under `string | number`, native read the number's bits as
an address. `typeArgumentsHeldOtherwise` (`lowering_element_fit.go`) judges each instance's type arguments against
their bounds. The pins are `go/tests/oracle/testdata/type_argument_fit`.

Each row is in the machine form verify's Mutants step runs by its name,
`go/compiler/lower/type-argument-fit.mutants.md:<row>`: its patch applied at the head, the named test goes red.

| Mutant                                                      | Patch                                                                  | Red                            | Run                                                                                                                                                                                           | Red rows                                                                        |
| ----------------------------------------------------------- | ---------------------------------------------------------------------- | ------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------- |
| A function's type arguments not judged against their bounds | `go/compiler/lower/mutants/type-argument-fit-functions-unjudged.patch` | `TestTypeArgumentFitsItsBound` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api; go test ./go/tests/oracle/ -count=1 -run '^TestTypeArgumentFitsItsBound$'` | every stop_ program but stop_class: the body reads the caller's number as a box |
| A class's type arguments not judged against their bounds    | `go/compiler/lower/mutants/type-argument-fit-classes-unjudged.patch`   | `TestTypeArgumentFitsItsBound` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api; go test ./go/tests/oracle/ -count=1 -run '^TestTypeArgumentFitsItsBound$'` | stop_class                                                                      |
