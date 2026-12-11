# 99-correctness-any-values: the plant of its own-key test

canJsonReportNoInputFiles is the adapter's rewrite that changes what tsc runs: a null and a primitive check stand ahead
of its two hasProperty reads, which still answer. `test.cjs`'s TestCanJsonReportNoInputFilesAnswersAsStock holds the
runtime pin's `-after` text, the text the adapter writes, to TypeScript 6.0.3's own function over a key that is absent,
one that is own and holds null, one that is inherited, and the other values a parsed tsconfig can be (#12z9g2x).

The plant is the rewrite the ruling warns of: a null check in place of the hasProperty pair. Its patch edits the pin's
`-after` text, so the adapter would write it and the test reads it. It answers true where stock answers false for an
own key holding null, and false where stock answers true for an inherited one, so the test is red at
`files own and null`. Verify's Mutants step runs the row by its name,
`adamic/language/adapt/99-correctness-any-values/own-keys.mutants.md:1`. The test needs no applied tree.

| Mutant     | Edit                                                                                                            | Patch                                                                      | Red                                           | Run                                                                                                                                                                                        |
| ---------- | --------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------- | --------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| null-check | The adapted canJsonReportNoInputFiles reads each key's value against null in place of its two hasProperty reads | `adamic/language/adapt/99-correctness-any-values/mutants/null-check.patch` | `TestCanJsonReportNoInputFilesAnswersAsStock` | `source go/setup/sandboxed-job.sh && sandboxed_npm adamic/language/api && NODE_PATH="$PWD/adamic/language/api/node_modules" node adamic/language/adapt/99-correctness-any-values/test.cjs` |
