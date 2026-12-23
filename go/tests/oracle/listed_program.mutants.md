# Listed program mutants

A recipe asked for one of several programs names them all in its product's key, and refuses one its list doesn't hold
(#tx0j3ea). Each mutant below turns the refusal's test red.

| Mutant              | Edit                                                                                                      | Patch                                                              | Red                                             | Run                                                                                                                              |
| ------------------- | --------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------ | ----------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------- |
| folder-by-its-start | A folder lists what its name only opens, so a program beside it is built and its product doesn't name it. | `go/tests/oracle/mutants/listed-program/folder-by-its-start.patch` | `TestAProgramIsListedByItsPathOrAFolderAboveIt` | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestAProgramIsListedByItsPathOrAFolderAboveIt$' ./go/tests/oracle/` |
| path-as-written     | A program that leaves its folder by a `..` counts as in it.                                               | `go/tests/oracle/mutants/listed-program/path-as-written.patch`     | `TestAProgramIsListedByItsPathOrAFolderAboveIt` | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestAProgramIsListedByItsPathOrAFolderAboveIt$' ./go/tests/oracle/` |
