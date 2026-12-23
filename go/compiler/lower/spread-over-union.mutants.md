# A spread that writes over a union's field (#xwhphp3)

A field typed `string | number` may be held as a bare number, by an object made with a narrower type, and one typed
`number | undefined` may be held as a reference, by one made with undefined. `spreadOverwrite` in
`lowering_spread_overwrite.go` therefore sends a write over either to `adamic_object_spread_with`, which reads how the
actual source holds each field. The pins are `go/tests/oracle/testdata/spread_over_union`.

Each row is in the machine form verify's Mutants step runs by its name,
`go/compiler/lower/spread-over-union.mutants.md:<row>`: its patch applied at the head, the named test goes red.

| Mutant                                                                                                  | Patch                                                            | Red                         | Run                                                                                                                                                                                        | Red rows                                                                                                                           |
| ------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------- | --------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------- |
| The field's declared type trusted for the slot the source holds, a union's or one that may be undefined | `go/compiler/lower/mutants/spread-over-union-type-trusted.patch` | `TestSpreadOverUnionAgrees` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api; go test ./go/tests/oracle/ -count=1 -run '^TestSpreadOverUnionAgrees$'` | every program, whose C stops calling adamic_object_spread_with; union, wider_string and maybe_number among them read a bad address |
