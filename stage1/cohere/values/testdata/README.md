# testdata

`values_fixtures.json` is every inline fixture of `valuesFixtures` in cohere 5360753e's `internal/format/css/values/oracle_test.go`, in its order: each row's name, and its value as `text`, the bytes the Go literal holds. `cohere_side_test.go` reads the values, the first cases the port is asked.

cohere has since moved its fixtures into `testdata/postcss_values_parser/parse_inputs.json` and cut them from 80 rows to the 27 its mutants need (#zs1tjbq). Those 27 are here too, with the same names and texts. The rest are not in cohere any more, so stage1 keeps all 80 as its own, and the comparison asks what it asked before.

The `malformed` flag cohere's rows carried is left out: it said which way the library must go, and no test here reads it.
