# testdata

`selector_fixtures.json` is every inline fixture of `selectorFixtures` in cohere 5360753e's `internal/format/css/selector/oracle_test.go`, in its order: each row's name, and its selector as `text`, the bytes the Go literal holds. `cohere_side_test.go` reads the selectors and asks them after the texts it gathers from cohere's test files.

cohere has since moved its fixtures into `testdata/postcss_selector_parser/parse_inputs.json` and cut them from 163 rows to the 55 its mutants need (#zs1tjbq). 51 of those 55 are here too, with the same names and texts; the other 4 are attribute rows cohere added after 5360753e. The rest of the 163 are not in cohere any more, so stage1 keeps them all as its own, and the comparison asks what it asked before.

The `malformed` flag cohere's rows carried is left out: it said which way the library must go, and no test here reads it.
