# testdata

`media_query_fixtures.json` is every inline fixture of `mediaQueryFixtures` in cohere 5360753e's `internal/format/css/media_query/oracle_test.go`, in its order: each row's name, and its params as `text`, the bytes the Go literal holds. `cohere_side_test.go` reads the params, the first cases the port is asked.

cohere has since moved its fixtures into `testdata/postcss_media_query_parser/parse_inputs.json` and cut them from 98 rows to the 21 its mutants need (#zs1tjbq). Those 21 are here too, with the same names and texts. The rest are not in cohere any more, so stage1 keeps all 98 as its own, and the comparison asks what it asked before.

The `throws` flag cohere's rows carried is left out: it said which way the library must go, and no test here reads it.
