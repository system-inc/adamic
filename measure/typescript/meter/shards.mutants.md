# The meter's shards: mutants

shards.py finds each group's suites by walking its folders, so no list of tests can drop one quietly (#kg1rhd6, Adamic
Loom's road). test_shards.py holds every `*_test.py` under the folders the meter owns, which it names apart from the
groups, to exactly one group or to its own `UNSHARDED` line. A folder dropped from the groups leaves its suites in none.

| Mutant                | Edit                                                                                    | Patch                                                                 | Red                                              | Run                                                                               |
| --------------------- | --------------------------------------------------------------------------------------- | --------------------------------------------------------------------- | ------------------------------------------------ | --------------------------------------------------------------------------------- |
| census-folder-dropped | The census group walks no folder, so the census replay's suite runs in no group at all. | `measure/typescript/meter/mutants/shards/census-folder-dropped.patch` | `test_every_owned_suite_is_in_exactly_one_group` | `cd measure/typescript/meter && python3 -E -S -B -m unittest -v test_shards 2>&1` |
