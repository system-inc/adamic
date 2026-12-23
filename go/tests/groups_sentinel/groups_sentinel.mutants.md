# Groups sentinel mutants

The mutant names the groups sentinel in a file that writes no groups shape.

| Mutant                   | Edit                                                    | Patch                                                                      | Red                                       | Run                                                                                                                                 |
| ------------------------ | ------------------------------------------------------- | -------------------------------------------------------------------------- | ----------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------- |
| sentinel-named-elsewhere | A test helper names the address of the groups sentinel. | `go/tests/groups_sentinel/testdata/mutants/sentinel-named-elsewhere.patch` | `TestGroupsSentinelNamesOnlyGroupsShapes` | `source go/setup/sandboxed-job.sh && go test -count=1 -run '^TestGroupsSentinelNamesOnlyGroupsShapes$' ./go/tests/groups_sentinel/` |
