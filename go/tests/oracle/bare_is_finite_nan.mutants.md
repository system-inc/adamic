# Mutants for the global isNaN and isFinite (#8dytqgc)

`TestBareIsFiniteAndIsNaN` (bare_is_finite_nan_test.go) holds `testdata/bare_is_finite_nan/numbers.a` to Node on
release native, sanitized native and the JavaScript backend. It prints, a line per value, what the global isNaN and
isFinite say of NaN, plus and minus Infinity, 0, -0, 1.25, and a 0/0 and a 1/-0 made at run time.

**M1, the global isNaN lowered as Number.isFinite.** builtin's arm for the global isNaN and isFinite
(`go/compiler/lower/object.go`) hands numberCall `isFinite` whichever of the two the program called, so the C and the
JavaScript both compile, and every row's isNaN column says what isFinite does: `NaN isNaN false`, where Node prints
`NaN isNaN true`. Red at `TestBareIsFiniteAndIsNaN/numbers.a`, "stdout differs".

Each row below is in the machine form verify's Mutants step runs by its name,
`go/tests/oracle/bare_is_finite_nan.mutants.md:<row>`: its patch is the planted text above, applied at the head, and
its Red test goes red.

| Mutant                                          | Patch                                                                | Red                                  | Run                                                                                                                                                                                                                                            |
| ----------------------------------------------- | -------------------------------------------------------------------- | ------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| M1, the global isNaN lowered as Number.isFinite | `go/tests/oracle/mutants/bare-is-finite-nan/isnan-as-isfinite.patch` | `TestBareIsFiniteAndIsNaN/numbers.a` | `source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && sandboxed_products ./go/tests/oracle; go test ./go/tests/oracle/ -count=1 -run '^TestBareIsFiniteAndIsNaN$/^numbers\.a$'` |
